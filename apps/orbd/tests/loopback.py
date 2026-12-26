"""Offline process fixture. Only local peers and a temporary owner directory."""
import asyncio
import contextlib
import json
import os
from pathlib import Path
import tempfile
import uuid

import aiohttp.web as web
import websockets


class Daemon:
    def __init__(self, binary=None, *, model=None, action=None, agent=None):
        self.binary = Path(binary or Path(__file__).resolve().parents[1] / "target/debug/orbd").resolve()
        self.model = model
        self.action = action
        self.agent = agent
        self.state = {}
        self.answers = {}
        self.log = []
        self.crashed = False
        self.events = asyncio.Condition()
        self.stack = contextlib.AsyncExitStack()

    async def __aenter__(self):
        try:
            await self.start()
            return self
        except BaseException:
            await self.stack.aclose()
            raise

    async def __aexit__(self, *_):
        await self.stack.aclose()

    async def start(self):
        home = self.home = Path(self.stack.enter_context(tempfile.TemporaryDirectory()))
        self.data = home / "data"
        self.data.mkdir(mode=0o700)
        if self.model:
            app = web.Application()
            app.router.add_get("/v1/models", self.models)
            app.router.add_post("/v1/chat/completions", self.completion)
            runner = web.AppRunner(app, access_log=None)
            await runner.setup()
            self.stack.push_async_callback(runner.cleanup)
            await web.TCPSite(runner, "127.0.0.1", 0).start()
            self.base = f"http://127.0.0.1:{runner.addresses[0][1]}/v1"
            (self.data / "models.json").write_text(json.dumps([{
                "ID": "local", "Kind": "openai-compatible", "BaseURL": self.base,
                "Model": "local", "KeyRef": "",
            }]))
        mounts = home / "bin"
        mounts.mkdir()
        if self.agent:
            shim = mounts / "codex-acp"
            shim.write_text(self.agent)
            shim.chmod(0o700)
        env = {"LANG": "C.UTF-8", "HOME": str(home), "PATH": str(mounts) + os.pathsep + "/usr/bin:/bin"}
        self.proc = await asyncio.create_subprocess_exec(
            self.binary, "-data-dir", self.data, env=env, cwd=home,
            stdin=asyncio.subprocess.DEVNULL, stdout=asyncio.subprocess.DEVNULL,
            stderr=asyncio.subprocess.PIPE)
        self.stack.push_async_callback(self.stop)
        discovery = self.data / "orbd.json"
        async with asyncio.timeout(5):
            while not discovery.exists():
                if self.proc.returncode is not None:
                    raise AssertionError((await self.proc.stderr.read()).decode()[:300])
                await asyncio.sleep(0.01)
        ep = json.loads(discovery.read_text())
        self.ws = await websockets.connect(f"ws://127.0.0.1:{ep['port']}/orb", proxy=None, max_size=8 << 20)
        self.stack.push_async_callback(self.ws.close)
        await self.send({"type": "hello", "payload": {"version": 1, "token": ep["token"], "capabilities": ["host.actions"]}})
        self.reader = asyncio.create_task(self.receive())
        self.stack.push_async_callback(self.cancel_reader)
        await self.wait(lambda state: "Settings" in state)

    async def models(self, request):
        return web.json_response({"data": [{"id": "local"}]})

    async def completion(self, request):
        request = await request.json()
        reply = await self.model(request)
        event = {"choices": [{"index": 0, "delta": reply, "finish_reason": "tool_calls" if "tool_calls" in reply else "stop"}]}
        return web.Response(text=f"data: {json.dumps(event)}\n\ndata: [DONE]\n\n", content_type="text/event-stream")

    async def send(self, frame):
        await self.ws.send(json.dumps(frame))

    async def receive(self):
        async for raw in self.ws:
            if not isinstance(raw, str):
                continue
            frame = json.loads(raw)
            kind = frame["type"]
            if kind == "state.snapshot":
                async with self.events:
                    self.state = frame["payload"]
                    self.events.notify_all()
            elif kind == "result":
                future = self.answers.pop(frame["id"])
                if not future.done():
                    future.set_result(frame)
            elif kind == "action.request":
                result = {}
                if self.action:
                    result = await self.action(frame["payload"])
                self.log.append(frame["payload"])
                await self.send({"type": "action.result", "id": frame["id"], "payload": result})

    async def call(self, method, *, fails=False, **args):
        key = str(uuid.uuid4())
        future = self.answers[key] = asyncio.get_running_loop().create_future()
        await self.send({"type": "command", "id": key, "payload": {"method": method, "args": args}})
        frame = await asyncio.wait_for(future, timeout=5)
        assert bool(frame.get("error")) == fails, (method, frame)
        return frame.get("payload")

    async def wait(self, predicate, seconds=5):
        async with asyncio.timeout(seconds):
            async with self.events:
                await self.events.wait_for(lambda: predicate(self.state))
                return self.state

    async def cancel_reader(self):
        self.reader.cancel()
        with contextlib.suppress(asyncio.CancelledError):
            await self.reader

    async def stop(self):
        if self.crashed:
            return
        if self.proc.returncode is None:
            self.proc.terminate()
            try:
                await asyncio.wait_for(self.proc.wait(), timeout=8)
            except asyncio.TimeoutError:
                self.proc.kill()
                await self.proc.wait()
                raise
        assert self.proc.returncode == 0, await self.proc.stderr.read()
        assert not (self.data / "orbd.json").exists()


def tool(name, args, index):
    return {"role": "assistant", "tool_calls": [{
        "index": 0, "id": f"call-{index}", "type": "function",
        "function": {"name": name, "arguments": json.dumps(args)},
    }]}
