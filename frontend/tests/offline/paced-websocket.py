"""Loopback fixture: emulate application RTT and serialized link bandwidth.
No Tailscale, TCP loss, TLS, or WebSocket extension compression is modeled.
"""
import json
import sys
import time
from websockets.sync.server import serve

with open(sys.argv[1], encoding='utf-8') as f:
    frames = json.load(f)
RTT = 0.5
BPS = 500_000


def handle(ws):
    mode = ws.recv()
    selected = frames['old'] if mode == 'pull' else frames['new']
    for i, frame in enumerate(selected):
        if mode == 'pull' and i:
            assert ws.recv() == 'next'
        if mode == 'pull' or i == 0:
            time.sleep(RTT)
        time.sleep(len(frame.encode()) * 8 / BPS)
        ws.send(frame)


with serve(handle, '127.0.0.1', 0, compression=None) as server:
    print(server.socket.getsockname()[1], flush=True)
    server.serve_forever()
