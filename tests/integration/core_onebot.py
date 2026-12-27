#!/usr/bin/env python3
"""Exercise the packaged video parser with official Core and OneBot 11.

Requires Python 3.11+, websockets 15 and FFmpeg/ffprobe. All listeners and
process state are isolated. A fixture executable supplies yt-dlp metadata.
The local test proxy answers the pinned HTTP CONNECT tunnel in process and
never contacts the public fixture address.
"""

import argparse
import asyncio
import ipaddress
import json
import os
from pathlib import Path
import socket
import sys
import subprocess
import tempfile
import threading
import time
from collections import Counter
from contextlib import contextmanager
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import unquote, urlsplit
from urllib.request import HTTPRedirectHandler, ProxyHandler, Request, build_opener
from uuid import uuid4

from websockets.asyncio.server import serve


PLUGIN = "alonabot-plugin-video-parser"
ADAPTER = "alonabot-adapter-onebot11"
INSTANCE = "video-test"
BOT, ACTOR, GROUP = 10001, 10002, 12345
FIXTURE_IP = "8.8.8.8"
ORIGIN = f"http://{FIXTURE_IP}"
VIDEOS = {f"av{index}": f"https://www.bilibili.com/video/av{index}" for index in range(1, 5)}
FIXTURE_TITLE = "Synthetic Test Video"
FIXTURE_AUTHOR = "Integration Fixture"
PHOTO_POST = "https://www.xiaohongshu.com/explore/photo123"


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


http = build_opener(ProxyHandler({}), NoRedirect())


def generate_fixture(directory, ffmpeg):
    path = directory / "fixture.mp4"
    subprocess.run([
        ffmpeg, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i",
        "color=size=64x48:rate=12:color=red:duration=1", "-f", "lavfi", "-i",
        "anullsrc=channel_layout=mono:sample_rate=24000", "-shortest", "-c:v", "libx264",
        "-pix_fmt", "yuv420p", "-c:a", "aac", "-movflags", "+faststart", str(path),
    ], check=True, timeout=15)
    return path.read_bytes()


def generate_extractor(directory, size):
    helper_dir = directory / "tools"
    helper_dir.mkdir()
    program = helper_dir / "yt-dlp"
    program.write_text(f"#!{sys.executable}\n" + f"""import json, sys
items = {dict([(url + '?p=1', key) for key, url in VIDEOS.items()] + [(PHOTO_POST, 'photo')])!r}
assert "--simulate" in sys.argv
assert "--ignore-config" in sys.argv
assert "--no-plugin-dirs" in sys.argv
assert sys.argv[sys.argv.index("--proxy") + 1].startswith("http://127.0.0.1:")
item = items[sys.argv[-1]]
assert '--cookies' not in sys.argv
with open({str(directory / 'extracted.txt')!r}, 'a') as log:
    log.write(item + '\\n')
print(json.dumps({{
    'title': {FIXTURE_TITLE!r}, 'uploader': {FIXTURE_AUTHOR!r},
    'duration': 601 if item == 'av4' else 1,
    'formats': [] if item == 'photo' else [{{'url': {f'{ORIGIN}/fixture.mp4'!r}, 'protocol': 'http',
                  'ext': 'mp4', 'vcodec': 'h264', 'acodec': 'aac', 'height': 48,
                  'filesize': {size}}}],
}}))
""")
    program.chmod(0o700)
    return helper_dir


@contextmanager
def fixture_proxy(fixture, counts):
    class Handler(BaseHTTPRequestHandler):
        protocol_version = "HTTP/1.1"

        def log_message(self, *_):
            pass

        def do_GET(self):
            if self.path != "/fixture.mp4" or self.headers.get("Authorization") is not None:
                self.send_error(404)
                return
            counts["downloads"] += 1
            self.send_response(200)
            self.send_header("Content-Type", "video/mp4")
            self.send_header("Content-Length", str(len(fixture)))
            self.end_headers()
            self.wfile.write(fixture)

    class Connect(BaseHTTPRequestHandler):
        def log_message(self, *_):
            pass

        def do_CONNECT(self):
            if self.path != f"{FIXTURE_IP}:80":
                self.send_error(403)
                return
            counts["tunnels"] += 1
            self.send_response(200, "Connection Established")
            self.end_headers()
            self.wfile.flush()
            self.connection.settimeout(12)
            Handler(self.connection, self.client_address, self.server)

    with ThreadingHTTPServer(("127.0.0.1", 0), Connect) as server:
        worker = threading.Thread(target=server.serve_forever, daemon=True)
        worker.start()
        try:
            yield f"http://127.0.0.1:{server.server_port}"
        finally:
            server.shutdown()
            worker.join()


class TestCore:
    def __init__(self, args, directory, helper_dir):
        self.args = args
        self.directory = directory
        self.data = directory / "data"
        self.log = directory / "core.log"
        self.data.mkdir(mode=0o700)
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        self.base = f"http://127.0.0.1:{port}"
        config = {"listen": f"127.0.0.1:{port}", "base_url": self.base, "default_locale": "zh-CN", "admins": [f"onebot11:{ACTOR}"]}
        (self.data / "core_config.json").write_text(json.dumps(config))
        self.env = {key: os.environ[key] for key in ("PATH", "LANG", "TZ") if key in os.environ}
        self.env.update({
            "PATH": os.pathsep.join((str(helper_dir), str(args.tools_dir), os.defpath)),
            "TMPDIR": str(directory),
            "XDG_CONFIG_HOME": str(directory / "config"),
            "XDG_DATA_HOME": str(directory / "local"),
        })

    def cli(self, *args):
        output = subprocess.run([
            self.args.core, *args, "--data-dir", self.data,
        ], env=self.env, cwd=self.directory, capture_output=True, text=True, timeout=25)
        if output.returncode:
            raise RuntimeError(f"Core CLI {args[0]} failed:\n{output.stdout}{output.stderr}")
        return json.loads(output.stdout) if output.stdout.strip() else None

    def api(self, route, method="GET", body=None):
        request = Request(self.base + route, method=method, headers={
            "Authorization": "Bearer " + (self.data / "admin_token").read_text().strip(),
            "Content-Type": "application/json",
        }, data=json.dumps(body).encode() if body is not None else None)
        with http.open(request, timeout=20) as response:
            return json.load(response)

    def configure(self, proxy, **options):
        route = f"/api/v1/plugins/{PLUGIN}/config"
        before = self.api(route)
        base = {
            "base_generation": before["active_generation"],
            "base_revision": before["active_revision"],
        }
        self.api(route + "/pending", "PATCH", {
            **base,
            "patch": {"proxy": proxy, **options},
        })
        result = self.api(route + "/apply", "POST", {**base, "operation_id": str(uuid4())})
        assert result["state"] == "applied", result
        templates = self.api(route)["schema"]["parsers"]["templates"]
        assert {"channels", "heybox"}.isdisjoint(templates)
        assert templates["bilibili"]["items"]["credential"]["secret"]
        assert all(template["items"]["token"]["secret"] for template in templates.values())

    @contextmanager
    def run(self):
        argv = [self.args.core, "run", "--console=false", "--data-dir", self.data]
        with self.log.open("wb") as output:
            process = subprocess.Popen(argv, env=self.env, cwd=self.directory, stdout=output, stderr=subprocess.STDOUT)
            try:
                yield process
            except Exception:
                print(self.log.read_text(errors="replace"))
                raise
            finally:
                if process.poll() is None:
                    process.terminate()
                    try:
                        process.wait(timeout=10)
                    except subprocess.TimeoutExpired:
                        process.kill()
                        process.wait(timeout=5)

    async def wait_until_ready(self, process):
        for _ in range(80):
            if process.poll() is not None:
                raise RuntimeError("Core exited during startup")
            if (self.data / "admin_token").exists():
                try:
                    await asyncio.to_thread(self.cli, "plugin", "list")
                    return
                except RuntimeError:
                    pass
            await asyncio.sleep(0.1)
        raise TimeoutError("Core did not finish starting")


def read_managed_media(base, wire_url, expected):
    origin, url = urlsplit(base), urlsplit(wire_url)
    assert (url.scheme, url.hostname, url.port) == (origin.scheme, origin.hostname, origin.port), url.path
    with http.open(wire_url, timeout=5) as response:
        got = response.read(len(expected) + 1)
    assert got == expected, f"Managed video differs from fixture ({len(got)} bytes)"
    assert got[4:8] == b"ftyp"


async def exercise(core, proxy, fixture, counts):
    outbound = asyncio.Queue()
    connected = asyncio.get_running_loop().create_future()
    reject_video = False
    file_delivery = core.args.file_delivery
    staged_files = []

    async def backend(ws):
        req_id = 0
        async for frame in ws:
            req_id += 1
            req = json.loads(frame)
            name, params = req["action"], req.get("params", {})
            status, retcode = "ok", 0
            if name == "get_login_info":
                value = {"user_id": BOT, "nickname": "Fixture Bot"}
            elif name == "get_group_info":
                value = {"group_id": GROUP, "group_name": "Fixture group"}
            elif name == "get_group_member_info":
                value = {"user_id": params["user_id"], "nickname": "Fixture User", "role": "member"}
            elif name == "upload_group_file":
                assert file_delivery and int(params["group_id"]) == GROUP
                assert params["name"] == "video.mp4"
                uri = urlsplit(params["file"])
                path = Path(unquote(uri.path))
                assert uri.scheme == "file" and not uri.netloc and path.parent == core.directory / "onebot-media"
                assert path.stat().st_mode & 0o777 == 0o600
                assert path.read_bytes() == fixture
                staged_files.append(path)
                if reject_video:
                    status, retcode = "failed", 1200
                await outbound.put(("video", status))
                value = {} if status == "ok" else None
            elif name in ("send_private_msg", "send_group_msg", "send_msg"):
                if "group_id" in params:
                    assert int(params["group_id"]) == GROUP, params
                else:
                    assert int(params["user_id"]) == ACTOR, params
                parts = params["message"]
                assert isinstance(parts, list), parts
                for part in parts:
                    if part["type"] == "video":
                        await asyncio.to_thread(read_managed_media, core.base, part["data"]["file"], fixture)
                        if reject_video:
                            status, retcode = "failed", 1200
                        await outbound.put(("video", status))
                text = "".join(part["data"]["text"] for part in parts if part["type"] == "text")
                if text and status == "ok":
                    await outbound.put(("text", text))
                value = {"message_id": 9000 + req_id} if status == "ok" else None
            else:
                raise AssertionError(f"Unexpected OneBot action {name}")
            await ws.send(json.dumps({"status": status, "retcode": retcode, "data": value, "echo": req["echo"]}))
            if name == "get_login_info" and not connected.done():
                connected.set_result(ws)

    async with serve(backend, "127.0.0.1", 0) as server:
        with core.run() as process:
            await core.wait_until_ready(process)
            for archive, component in ((core.args.adapter, ADAPTER), (core.args.plugin, PLUGIN)):
                await asyncio.to_thread(core.cli, "plugin", "install", archive, "--yes")
                await asyncio.to_thread(core.cli, "plugin", "enable", component)
            installed = await asyncio.to_thread(core.cli, "plugin", "list")
            components = {component["ID"]: component for component in installed}
            assert components[ADAPTER]["State"] == "Activated", components[ADAPTER]
            assert components[PLUGIN]["State"] == "Activated", components[PLUGIN]
            await asyncio.to_thread(core.configure, proxy, delivery="file" if file_delivery else "video", dedup_seconds=90,
                                    parsers=[{"bilibili": {"credential": json.dumps({"access_token": "fixture"})}},
                                             {"douyin": {}}, {"bilibili": {}}, {"douyin": {}}])
            ws_port = server.sockets[0].getsockname()[1]
            config = core.directory / "instance.json"
            settings = {"ws_url": f"ws://127.0.0.1:{ws_port}"}
            if file_delivery:
                shared = core.directory / "onebot-media"
                shared.mkdir(mode=0o700)
                settings["media_dir"] = {"local": str(shared)}
            config.write_text(json.dumps(settings))
            await asyncio.to_thread(core.cli, "adapter", "instance", "create", ADAPTER, INSTANCE, "--config", config)
            ws = await asyncio.wait_for(connected, 8)

            async def incoming(message_id, text, mention=None, *, private=False, actor=ACTOR, extra=()):
                segments = [{"type": "text", "data": {"text": text}}]
                if mention:
                    segments.insert(0, {"type": "at", "data": {"qq": str(mention)}})
                await ws.send(json.dumps({
                    "time": int(time.time()), "self_id": BOT, "post_type": "message",
                    "message_type": "private" if private else "group", "sub_type": "friend" if private else "normal",
                    "message_id": message_id, "user_id": actor, **({} if private else {"group_id": GROUP}),
                    "message": [*segments, *extra], "raw_message": text, "sender": {"role": "member", "nickname": "Fixture User"},
                }))

            async def video(status):
                observed = await asyncio.wait_for(outbound.get(), 20)
                assert observed == ("video", status), observed

            async def text(*parts):
                kind, value = await asyncio.wait_for(outbound.get(), 20)
                assert kind == "text" and all(fragment in value for fragment in parts), (kind, value)

            async def quiet(seconds=0.6):
                try:
                    unexpected = await asyncio.wait_for(outbound.get(), seconds)
                except asyncio.TimeoutError:
                    return
                raise AssertionError(f"Unexpected automated output: {unexpected}")

            async def extracted_at_least(count):
                path = core.directory / "extracted.txt"
                for _ in range(160):
                    if path.exists() and len(path.read_text().splitlines()) >= count:
                        return
                    await asyncio.sleep(0.05)
                raise AssertionError(f"Expected at least {count} extractions")

            await incoming(30, "/解析器登录 B站")
            await text("请私聊")
            await incoming(38, "/解析器退出 B站")
            await text("请私聊")
            await incoming(31, "/解析器登录", private=True)
            await text("B 站", "已填写", "未验证")
            await incoming(32, "/解析器登录 B站", private=True)
            await text("游客解析", "扫码", "刷新")
            await incoming(33, "/解析器退出 B站", private=True)
            await text("已清除")
            await incoming(34, "/关闭解析")
            await text("关闭自动解析")
            await asyncio.to_thread(core.cli, "plugin", "restart", PLUGIN)
            await incoming(35, "/解析器登录", private=True)
            await text("未填写")
            await incoming(36, VIDEOS["av1"], mention=BOT)
            await quiet()
            await incoming(37, "/启用解析")
            await text("启用自动解析")
            await incoming(1, VIDEOS["av1"])
            await video("ok")
            await quiet()
            print("通过：默认自动解析，托管 MP4 字节一致", flush=True)

            await incoming(2, "https://weixin.qq.com/sph/Example123 " + VIDEOS["av2"], mention=BOT)
            await video("ok")
            await quiet()
            await incoming(12, VIDEOS["av2"], mention=BOT)
            await text("刚在这个会话里处理过")
            await quiet()
            print("PASS mention sends media only, skips placeholder, and suppresses repeat", flush=True)

            reject_video = True
            await incoming(3, VIDEOS["av3"])
            await video("failed")
            await text("聊天平台未接收该视频")
            reject_video = False
            await incoming(13, VIDEOS["av3"])
            await video("ok")
            print("通过：拒收后立即重发同一链接", flush=True)

            await incoming(4, VIDEOS["av4"])
            await text("视频超出了设置的时长上限")

            await incoming(7, PHOTO_POST, private=True)
            await extracted_at_least(6)
            await quiet()
            await incoming(17, PHOTO_POST, mention=BOT)
            await extracted_at_least(7)
            await quiet()
            print("PASS image post is silent in private and mentioned group messages", flush=True)

            for message_id, url in enumerate((
                "https://weixin.qq.com/sph/Example123",
                "https://www.xiaoheihe.cn/app/bbs/link/123456",
            ), start=5):
                await incoming(message_id + 10, url, mention=BOT)
            await quiet()

            await incoming(19, VIDEOS["av3"], actor=BOT)
            await incoming(20, VIDEOS["av3"], extra=({"type": "video", "data": {"file": "fixture.mp4"}},))
            await incoming(21, VIDEOS["av3"], mention=99999)
            await quiet()
            extracted = (core.directory / "extracted.txt").read_text().splitlines()
            assert extracted == ["av1", "av2", "av3", "av3", "av4", "photo", "photo"], extracted
            assert counts["downloads"] == 4 and counts["tunnels"] >= 1, counts
            print("PASS placeholders, media reposts, self messages and messages mentioning another account are quiet", flush=True)
            if file_delivery:
                assert len(staged_files) == 4 and not any(path.exists() for path in staged_files)
                print("PASS MP4 file delivery, file permissions and cleanup", flush=True)
            await ws.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--core", type=Path, required=True)
    parser.add_argument("--adapter", type=Path, required=True)
    parser.add_argument("--plugin", type=Path, required=True)
    parser.add_argument("--tools-dir", type=Path, required=True, help="Directory containing ffmpeg and ffprobe")
    parser.add_argument("--file-delivery", action="store_true", help="Test MP4 file delivery through a private shared directory")
    args = parser.parse_args()
    for name in ("core", "adapter", "plugin", "tools_dir"):
        setattr(args, name, getattr(args, name).resolve(strict=True))
    assert ipaddress.ip_address(FIXTURE_IP).is_global
    with tempfile.TemporaryDirectory(prefix="alona-video-e2e-") as directory:
        directory = Path(directory)
        fixture = generate_fixture(directory, args.tools_dir / "ffmpeg")
        helper_dir = generate_extractor(directory, len(fixture))
        counts = Counter()
        with fixture_proxy(fixture, counts) as proxy:
            asyncio.run(exercise(TestCore(args, directory, helper_dir), proxy, fixture, counts))


if __name__ == "__main__":
    main()
