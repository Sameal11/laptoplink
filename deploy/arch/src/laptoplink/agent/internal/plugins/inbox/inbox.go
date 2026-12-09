// Package inbox moves links and files between the phone and the laptop.
//
// Phone -> laptop: SendLink (opens or saves a link) and Receive (a file saved only in the inbox folder,
// fingerprint needed). Laptop -> phone: items queued by `agentctl send`, delivered through Subscribe
// and Fetch. Fetch serves only files the user queued locally, looked up by id, never by path.
package inbox

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/Sameal11/laptoplink/agent/gen/laptoplink/v1"
	"github.com/Sameal11/laptoplink/agent/internal/audit"
	"github.com/Sameal11/laptoplink/agent/internal/authctx"
	"github.com/Sameal11/laptoplink/agent/internal/config"
)

const (
	chunkSize = 256 << 10
	maxItems  = 50
	itemTTL   = 24 * time.Hour
	maxURLLen = 2048
)

type item struct {
	pb  *pb.InboxItem
	src string // local path for FILE items
}

type Plugin struct {
	pb.UnimplementedInboxServer
	Dir             string // absolute inbox folder
	OpenLinks       bool
	RequireApproval bool
	MaxBytes        int64
	Audit           audit.Logger
	Open            func(url string) error   // overridable in tests
	Notify          func(title, body string) // optional desktop notification

	mu    sync.Mutex
	items []item
	subs  map[chan *pb.InboxItem]struct{}
}

func New(c config.InboxConfig, maxFileMB int, al audit.Logger) *Plugin {
	dir := config.ExpandHome(c.Dir)
	return &Plugin{Dir: dir, OpenLinks: c.OpenLinks, RequireApproval: c.RequireApproval, MaxBytes: int64(maxFileMB) << 20, Audit: al,
		Open: xdgOpen, subs: map[chan *pb.InboxItem]struct{}{}}
}

func (p *Plugin) Name() string                     { return "inbox" }
func (p *Plugin) Permission() string               { return "files" }
func (p *Plugin) Register(s grpc.ServiceRegistrar) { pb.RegisterInboxServer(s, p) }

func (p *Plugin) notify(title, body string) {
	if p.Notify != nil {
		p.Notify(title, body)
	}
}

func xdgOpen(u string) error {
	cmd := exec.Command("xdg-open", u)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

func (p *Plugin) log(ctx context.Context, action, detail, result string) {
	d, _ := authctx.Device(ctx)
	p.Audit.Log(audit.Event{Kind: audit.File, DeviceID: d.ID, Action: "inbox-" + action, Result: result, Detail: detail})
}

// ValidateURL accepts only absolute http and https links.
func ValidateURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > maxURLLen || strings.ContainsAny(raw, "\x00\r\n") {
		return "", errors.New("invalid link")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("only http and https links are accepted")
	}
	return u.String(), nil
}

func (p *Plugin) SendLink(ctx context.Context, l *pb.Link) (*pb.Ack, error) {
	u, err := ValidateURL(l.GetUrl())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if err := os.MkdirAll(p.Dir, 0o700); err == nil {
		if f, err := os.OpenFile(filepath.Join(p.Dir, "links.txt"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			fmt.Fprintf(f, "%s\t%s\n", time.Now().Format(time.RFC3339), u)
			f.Close()
		}
	}
	if p.OpenLinks && p.Open != nil {
		if err := p.Open(u); err != nil {
			p.log(ctx, "link", u, "saved, open failed")
			return &pb.Ack{Ok: true, Message: "saved, could not open"}, nil
		}
	}
	p.log(ctx, "link", u, "ok")
	p.notify("Link from your phone", u)
	return &pb.Ack{Ok: true}, nil
}

// SafeName reduces a client-supplied name to a plain file name.
func SafeName(n string) (string, error) {
	n = filepath.Base(strings.ReplaceAll(n, "\\", "/"))
	n = strings.TrimLeft(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, n), ". ")
	if n == "" || n == "." || n == ".." || strings.ContainsRune(n, '/') || len(n) > 200 {
		return "", errors.New("invalid file name")
	}
	return n, nil
}

func UniquePath(dir, name string) string {
	p := filepath.Join(dir, name)
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 1; ; i++ {
		if _, err := os.Lstat(p); os.IsNotExist(err) {
			return p
		}
		p = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))
	}
}

func (p *Plugin) Receive(stream grpc.ClientStreamingServer[pb.UploadChunk, pb.UploadReply]) error {
	ctx := stream.Context()
	if p.RequireApproval {
		if err := authctx.RequireApproval(ctx); err != nil {
			return err
		}
	}
	first, err := stream.Recv()
	if err != nil || first.GetHeader() == nil {
		return status.Error(codes.InvalidArgument, "first message must be the header")
	}
	h := first.GetHeader()
	name, err := SafeName(h.GetPath())
	if err != nil {
		return status.Error(codes.InvalidArgument, err.Error())
	}
	if h.GetSize() > p.MaxBytes {
		return status.Error(codes.FailedPrecondition, "file exceeds max_file_mb")
	}
	if err := os.MkdirAll(p.Dir, 0o700); err != nil {
		return status.Error(codes.Internal, "cannot create inbox folder")
	}
	tmp, err := os.CreateTemp(p.Dir, ".laptoplink-recv-*")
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
		if written > p.MaxBytes {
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
	os.Chmod(tmp.Name(), 0o600)
	dst := UniquePath(p.Dir, name)
	if err := os.Rename(tmp.Name(), dst); err != nil {
		return status.Error(codes.Internal, "rename failed")
	}
	p.log(ctx, "receive", dst, "ok")
	p.notify("File from your phone", filepath.Base(dst))
	return stream.SendAndClose(&pb.UploadReply{Path: dst, BytesWritten: written})
}

// ---- laptop -> phone ----

func newID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func (p *Plugin) push(it item) {
	p.mu.Lock()
	cutoff := time.Now().Add(-itemTTL).Unix()
	kept := p.items[:0]
	for _, o := range p.items {
		if o.pb.UnixTime >= cutoff {
			kept = append(kept, o)
		}
	}
	p.items = append(kept, it)
	if len(p.items) > maxItems {
		p.items = p.items[len(p.items)-maxItems:]
	}
	for ch := range p.subs {
		select {
		case ch <- it.pb:
		default:
		}
	}
	p.mu.Unlock()
}

// PushLink queues a link for the phone (used by agentctl).
func (p *Plugin) PushLink(raw string) error {
	u, err := ValidateURL(raw)
	if err != nil {
		return err
	}
	p.push(item{pb: &pb.InboxItem{Id: newID(), Kind: pb.InboxItem_LINK, Name: u, Url: u, UnixTime: time.Now().Unix()}})
	return nil
}

// PushFile queues a local file for the phone (used by agentctl).
func (p *Plugin) PushFile(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errors.New("path must be absolute")
	}
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return "", errors.New("not a regular file")
	}
	if st.Size() > p.MaxBytes {
		return "", errors.New("file exceeds max_file_mb")
	}
	id := newID()
	p.push(item{src: path, pb: &pb.InboxItem{Id: id, Kind: pb.InboxItem_FILE, Name: filepath.Base(path), Size: st.Size(), UnixTime: time.Now().Unix()}})
	return id, nil
}

func (p *Plugin) Subscribe(_ *pb.Empty, stream grpc.ServerStreamingServer[pb.InboxItem]) error {
	ch := make(chan *pb.InboxItem, 16)
	p.mu.Lock()
	p.subs[ch] = struct{}{}
	cutoff := time.Now().Add(-itemTTL).Unix()
	var pending []*pb.InboxItem
	for _, it := range p.items {
		if it.pb.UnixTime >= cutoff {
			pending = append(pending, it.pb)
		}
	}
	p.mu.Unlock()
	defer func() { p.mu.Lock(); delete(p.subs, ch); p.mu.Unlock() }()
	for _, it := range pending {
		if err := stream.Send(it); err != nil {
			return err
		}
	}
	for {
		select {
		case <-stream.Context().Done():
			return nil
		case it := <-ch:
			if err := stream.Send(it); err != nil {
				return err
			}
		}
	}
}

func (p *Plugin) find(id string) (item, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, it := range p.items {
		if it.pb.Id == id {
			return it, true
		}
	}
	return item{}, false
}

func (p *Plugin) Fetch(r *pb.FetchRequest, stream grpc.ServerStreamingServer[pb.FileChunk]) error {
	ctx := stream.Context()
	it, ok := p.find(r.GetId())
	if !ok || it.src == "" {
		return status.Error(codes.NotFound, "no such item")
	}
	f, err := os.Open(it.src)
	if err != nil {
		return status.Error(codes.NotFound, "file is gone")
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > p.MaxBytes {
		return status.Error(codes.FailedPrecondition, "cannot send this file")
	}
	buf := make([]byte, chunkSize)
	first := true
	for {
		n, rerr := f.Read(buf)
		if n > 0 {
			c := &pb.FileChunk{Data: buf[:n]}
			if first {
				c.TotalSize, first = st.Size(), false
			}
			if err := stream.Send(c); err != nil {
				return err
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return status.Error(codes.Internal, "read error")
		}
	}
	if first {
		stream.Send(&pb.FileChunk{})
	}
	p.log(ctx, "fetch", it.src, "ok")
	return nil
}
