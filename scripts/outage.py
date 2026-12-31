#!/usr/bin/env python3
"""A connection that can fail, in front of the synthetic fixture only.

The test apps sign in to 127.0.0.1:29434. A test switches the connection with
a request to http://127.0.0.1:29435/up, /refuse, /silent or /slow. A slow
server answers at once, but a library takes six seconds.
"""
import http.server
import select
import socket
import socketserver
import threading
import time

mode = "up"
live = set()


class Relay(socketserver.BaseRequestHandler):
    def handle(self):
        live.add(self.request)
        try:
            if mode == "refuse":
                return
            if mode == "silent":
                while mode == "silent" and self.request.recv(65536):
                    pass
                return
            with socket.create_connection(("127.0.0.1", 29432)) as server:
                live.add(server)
                slept = False
                pair = {self.request: server, server: self.request}
                while mode in ("up", "slow"):
                    for end in select.select(list(pair), [], [], 1)[0]:
                        data = end.recv(65536)
                        if not data:
                            return
                        if mode == "slow" and end is server and len(data) > 8000 and not slept:
                            slept = True
                            time.sleep(6)
                        pair[end].sendall(data)
        except OSError:
            pass
        finally:
            live.discard(self.request)


class Control(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        global mode
        name = self.path.strip("/")
        if name in ("up", "refuse", "silent", "slow"):
            mode = name
            for end in list(live):
                try:
                    end.shutdown(socket.SHUT_RDWR)
                except OSError:
                    pass
        self.send_response(200 if name == mode else 404)
        self.end_headers()
        self.wfile.write(mode.encode())

    def log_message(self, *_):
        pass


class Server(socketserver.ThreadingTCPServer):
    allow_reuse_address = True
    daemon_threads = True
    request_queue_size = 64


if __name__ == "__main__":
    threading.Thread(target=Server(("127.0.0.1", 29434), Relay).serve_forever, daemon=True).start()
    print("Sign in to 127.0.0.1:29434", flush=True)
    http.server.ThreadingHTTPServer(("127.0.0.1", 29435), Control).serve_forever()
