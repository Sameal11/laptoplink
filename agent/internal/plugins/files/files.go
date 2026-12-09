package files

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/Sameal11/laptoplink/agent/gen/laptoplink/v1"
	"github.com/Sameal11/laptoplink/agent/internal/audit"
	"github.com/Sameal11/laptoplink/agent/internal/authctx"
)

const (
	chunkSize  = 256 << 10
	maxEntries = 5000
)

type Plugin struct {
	pb.UnimplementedFilesServer
	Policy *Policy
	Audit  audit.Logger
	Locked func(context.Context) bool // nil = never treated as locked

	mu     sync.Mutex
	grants map[string]time.Time // device id -> approval valid until
}

func New(p *Policy, al audit.Logger) *Plugin { return &Plugin{Policy: p, Audit: al} }

func (p *Plugin) Name() string                     { return "files" }
func (p *Plugin) Permission() string               { return "files" }
func (p *Plugin) Register(s grpc.ServiceRegistrar) { pb.RegisterFilesServer(s, p) }

func (p *Plugin) canWrite(ctx context.Context) bool {
	d, ok := authctx.Device(ctx)
	if !ok {
		return false
	}
	return !p.Policy.ReadOnly || d.Has("files:write")
}

func (p *Plugin) log(ctx context.Context, action, path, result string) {
	d, _ := authctx.Device(ctx)
	p.Audit.Log(audit.Event{Kind: audit.File, DeviceID: d.ID, Action: action, Result: result, Detail: path})
}

func (p *Plugin) check(ctx context.Context, action, path string) (string, error) {
	res, sens, err := p.Policy.Check(path)
	if err != nil {
		p.log(ctx, action, path, "denied")
		return "", status.Errorf(codes.PermissionDenied, "%v", err)
	}
	if sens {
		if err := authctx.RequireApproval(ctx); err != nil {
			p.log(ctx, action, path, "approval missing")
			return "", err
		}
	} else if p.needsApproval(ctx) && !p.granted(ctx) {
		if err := authctx.RequireApproval(ctx); err != nil {
			p.log(ctx, action, path, "approval missing")
			return "", err
		}
		p.grant(ctx)
	}
	return res, nil
}

// granted reports whether this phone recently proved itself with a fingerprint.
func (p *Plugin) granted(ctx context.Context) bool {
	d, ok := authctx.Device(ctx)
	if !ok || p.Policy.ApprovalTTL <= 0 {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return time.Now().Before(p.grants[d.ID])
}

func (p *Plugin) grant(ctx context.Context) {
	d, ok := authctx.Device(ctx)
	if !ok || p.Policy.ApprovalTTL <= 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.grants == nil {
		p.grants = map[string]time.Time{}
	}
	p.grants[d.ID] = time.Now().Add(p.Policy.ApprovalTTL)
}

// Revoke drops a device's grant (called when a device is revoked or its permissions change).
func (p *Plugin) Revoke(deviceID string) {
	p.mu.Lock()
	delete(p.grants, deviceID)
	p.mu.Unlock()
}

// needsApproval applies files.approval to normal (non-sensitive) folders.
func (p *Plugin) needsApproval(ctx context.Context) bool {
	switch p.Policy.Approval {
	case "always":
		return true
	case "never":
		return false
	}
	return p.Locked != nil && p.Locked(ctx)
}

func (p *Plugin) Roots(ctx context.Context, _ *pb.Empty) (*pb.RootList, error) {
	allow, sens := p.Policy.Roots()
	w := p.canWrite(ctx)
	out := &pb.RootList{}
	for _, r := range allow {
		out.Roots = append(out.Roots, &pb.Root{Name: filepath.Base(r), Path: r, Writable: w})
	}
	for _, r := range sens {
		out.Roots = append(out.Roots, &pb.Root{Name: filepath.Base(r), Path: r, Sensitive: true, Writable: w})
	}
	return out, nil
}

func (p *Plugin) List(ctx context.Context, r *pb.ListRequest) (*pb.ListReply, error) {
	res, err := p.check(ctx, "list", r.GetPath())
	if err != nil {
		return nil, err
	}
	ents, err := os.ReadDir(res)
	if err != nil {
		return nil, status.Errorf(codes.NotFound, "cannot read directory")
	}
	out := &pb.ListReply{Path: res}
	for _, e := range ents {
		child := filepath.Join(res, e.Name())
		if _, _, err := p.Policy.Check(child); err != nil {
			continue // hide anything that resolves into a denied area
		}
		info, err := os.Stat(child)
		if err != nil {
			continue
		}
		out.Entries = append(out.Entries, &pb.FileEntry{Name: e.Name(), IsDir: info.IsDir(), Size: info.Size(), MtimeUnix: info.ModTime().Unix()})
		if len(out.Entries) >= maxEntries {
			break
		}
	}
	sort.Slice(out.Entries, func(i, j int) bool {
		a, b := out.Entries[i], out.Entries[j]
		if a.IsDir != b.IsDir {
			return a.IsDir
		}
		return a.Name < b.Name
	})
	p.log(ctx, "list", res, "ok")
	return out, nil
}

func (p *Plugin) Download(r *pb.DownloadRequest, stream grpc.ServerStreamingServer[pb.FileChunk]) error {
	ctx := stream.Context()
	res, err := p.check(ctx, "download", r.GetPath())
	if err != nil {
		return err
	}
	f, err := os.Open(res)
	if err != nil {
		return status.Error(codes.NotFound, "cannot open file")
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return status.Error(codes.InvalidArgument, "not a regular file")
	}
	if st.Size() > p.Policy.MaxBytes {
		return status.Error(codes.FailedPrecondition, "file exceeds max_file_mb")
	}
	if r.GetOffset() < 0 || r.GetOffset() > st.Size() {
		return status.Error(codes.InvalidArgument, "bad offset")
	}
	if _, err := f.Seek(r.GetOffset(), io.SeekStart); err != nil {
		return status.Error(codes.Internal, "seek")
	}
	buf := make([]byte, chunkSize)
	first := true
	var sent int64
	for {
		n, rerr := f.Read(buf)
		if n > 0 {
			c := &pb.FileChunk{Data: buf[:n]}
			if first {
				c.TotalSize = st.Size()
				first = false
			}
			if err := stream.Send(c); err != nil {
				return err
			}
			sent += int64(n)
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return status.Error(codes.Internal, "read error")
		}
	}
	if first { // empty file: still send the size
		stream.Send(&pb.FileChunk{TotalSize: 0})
	}
	p.log(ctx, "download", res, "ok")
	return nil
}

func (p *Plugin) Upload(stream grpc.ClientStreamingServer[pb.UploadChunk, pb.UploadReply]) error {
	ctx := stream.Context()
	if !p.canWrite(ctx) {
		return status.Error(codes.PermissionDenied, "uploads need the files:write permission")
	}
	first, err := stream.Recv()
	if err != nil {
		return status.Error(codes.InvalidArgument, "missing header")
	}
	h := first.GetHeader()
	if h == nil {
		return status.Error(codes.InvalidArgument, "first message must be the header")
	}
	res, _, err := p.Policy.Check(h.GetPath())
	if err != nil {
		p.log(ctx, "upload", h.GetPath(), "denied")
		return status.Errorf(codes.PermissionDenied, "%v", err)
	}
	if err := authctx.RequireApproval(ctx); err != nil { // uploads always need a fingerprint
		return err
	}
	if h.GetSize() > p.Policy.MaxBytes {
		return status.Error(codes.FailedPrecondition, "file exceeds max_file_mb")
	}
	if !isDir(filepath.Dir(res)) {
		return status.Error(codes.NotFound, "destination folder does not exist")
	}
	if _, err := os.Lstat(res); err == nil && !h.GetOverwrite() {
		return status.Error(codes.AlreadyExists, "file exists")
	}
	tmp, err := os.CreateTemp(filepath.Dir(res), ".laptoplink-upload-*")
	if err != nil {
		return status.Error(codes.Internal, "cannot create temp file")
	}
	defer os.Remove(tmp.Name())
	var written int64
	for {
		m, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			tmp.Close()
			return err
		}
		d := m.GetData()
		written += int64(len(d))
		if written > p.Policy.MaxBytes {
			tmp.Close()
			return status.Error(codes.FailedPrecondition, "file exceeds max_file_mb")
		}
		if _, err := tmp.Write(d); err != nil {
			tmp.Close()
			return status.Error(codes.Internal, "write failed")
		}
	}
	if err := tmp.Close(); err != nil {
		return status.Error(codes.Internal, "close failed")
	}
	if err := os.Chmod(tmp.Name(), 0o600); err != nil {
		return status.Error(codes.Internal, "chmod failed")
	}
	if err := os.Rename(tmp.Name(), res); err != nil {
		return status.Error(codes.Internal, "rename failed")
	}
	p.log(ctx, "upload", res, "ok")
	return stream.SendAndClose(&pb.UploadReply{Path: res, BytesWritten: written})
}
