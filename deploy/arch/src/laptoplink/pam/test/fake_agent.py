"""Fake laptoplink agent for the PAM module tests. Test-only.

usage: python3 -I fake_agent.py SOCKET_PATH BEHAVIOUR LOGFILE

Behaviours: ok, deny, deny-bare, unavailable, silent, garbage-long, split,
drip, close, nul, crlf, ok-with-junk, okx.
Every received request line is appended to LOGFILE.
"""
import os
import socket
import sys
import threading
import time

path, behaviour, logfile = sys.argv[1], sys.argv[2], sys.argv[3]

srv = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
srv.bind(path)
os.chmod(path, 0o600)
srv.listen(8)


def read_line(conn):
    buf = b""
    while not buf.endswith(b"\n"):
        chunk = conn.recv(1)
        if not chunk:
            break
        buf += chunk
    return buf


def handle(conn):
    try:
        req = read_line(conn)
        with open(logfile, "ab") as f:
            f.write(req)
        if behaviour == "ok":
            conn.sendall(b"OK\n")
        elif behaviour == "deny":
            conn.sendall(b"DENY phone refused\n")
        elif behaviour == "deny-bare":
            conn.sendall(b"DENY\n")
        elif behaviour == "unavailable":
            conn.sendall(b"UNAVAILABLE no phone connected\n")
        elif behaviour == "silent":
            time.sleep(60)
        elif behaviour == "garbage-long":
            conn.sendall(b"OK" + b"A" * 600)  # no newline, over the cap
            time.sleep(5)
        elif behaviour == "split":
            conn.sendall(b"O")
            time.sleep(0.3)
            conn.sendall(b"K")
            time.sleep(0.3)
            conn.sendall(b"\n")
        elif behaviour == "drip":
            for _ in range(100):  # one byte every 0.2 s, never a newline
                conn.sendall(b"O")
                time.sleep(0.2)
        elif behaviour == "close":
            pass  # close without answering
        elif behaviour == "nul":
            conn.sendall(b"OK\x00evil\n")
        elif behaviour == "crlf":
            conn.sendall(b"OK\r\n")
        elif behaviour == "ok-with-junk":
            conn.sendall(b"OK\nextra\n")
        elif behaviour == "okx":
            conn.sendall(b"OKAY\n")
    except OSError:
        pass
    finally:
        conn.close()


while True:
    c, _ = srv.accept()
    threading.Thread(target=handle, args=(c,), daemon=True).start()
