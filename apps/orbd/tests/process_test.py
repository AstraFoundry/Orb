"""Exercise production transports with a loopback provider and a local ACP peer."""
import asyncio
import fcntl
import hashlib
import json
import os
import signal
import sqlite3
import sys
import unittest
from loopback import Daemon, tool


AGENT = f"#!{sys.executable}\n" + r'''
import json, os, sys, uuid
from pathlib import Path

def send(**message):
    print(json.dumps({"jsonrpc":"2.0", **message}),flush=True)

sid = str(uuid.uuid4())
for line in sys.stdin:
    msg = json.loads(line)
    method = msg.get("method")
    if method == "initialize":
        send(id=msg["id"],result={"protocolVersion":1,"agentInfo":{"version":"1.0.0"},"agentCapabilities":{"loadSession":True}})
    elif method == "session/new":
        send(id=msg["id"],result={"sessionId":sid})
    elif method == "session/load":
        sid = msg["params"]["sessionId"]
        send(id=msg["id"],result={})
    elif method == "session/prompt":
        Path("worker.pid").write_text(str(os.getpid()))
        turn = msg["id"]
        send(method="session/request_permission",id="edit",params={"sessionId":sid,
              "toolCall":{"toolCallId":"t","title":"Write","kind":"edit","rawInput":{"path":"output"}},
              "options":[{"optionId":"yes","name":"Allow","kind":"allow_once"},{"optionId":"no","name":"Deny","kind":"reject_once"}]})
    elif method == "session/cancel":
        send(id=turn,result={"stopReason":"cancelled"})
    elif msg.get("id") == "edit":
        result=msg["result"]["outcome"]
        if result["outcome"]=="cancelled":
            continue
        approved=result.get("optionId")=="yes"
        if approved:
            with Path("output").open("a") as f:
                f.write("verified\n")
        send(method="session/update",params={"sessionId":sid,"update":{"sessionUpdate":"tool_call",
             "title":"Write","toolCallId":"t","kind":"edit","status":"completed" if approved else "failed"}})
        send(method="session/update",params={"sessionId":sid,"update":{"sessionUpdate":"agent_message_chunk",
             "content":{"type":"text","text":"Written" if approved else "Denied"}}})
        send(id=turn,result={"stopReason":"end_turn" if approved else "refusal"})
'''


async def ready(d):
    await d.wait(lambda v: any(a["ID"] == "codex" and a["Availability"] == "ready" for a in v["Agents"]))


async def session(d, status):
    state = await d.wait(lambda v: v["Sessions"] and v["Sessions"][0]["Status"] == status)
    return state["Sessions"][0]


class Process(unittest.IsolatedAsyncioTestCase):
    async def test_permission_is_bound_to_the_current_request(self):
        async with Daemon(agent=AGENT) as d:
            await ready(d)
            sid = await d.call("openSession", session={"Agent": "codex", "Cwd": str(d.home), "Prompt": "Prepare output"})
            first = (await session(d, "waiting"))["Pending"]["ID"]
            await d.call("answer", id=sid, request_id=first, option_id="unknown", fails=True)
            await d.call("answer", id=sid, request_id=first, option_id="no")
            self.assertEqual((await session(d, "failed"))["StopReason"], "refusal")
            self.assertFalse((d.home / "output").exists())
            await d.call("prompt", id=sid, text="Proceed once")
            second = (await session(d, "waiting"))["Pending"]["ID"]
            self.assertNotEqual(first, second)
            await d.call("answer", id=sid, request_id=first, option_id="yes", fails=True)
            self.assertFalse((d.home / "output").exists())
            await d.call("answer", id=sid, request_id=second, option_id="yes")
            ended = await session(d, "idle")
            self.assertEqual(ended["StopReason"], "end_turn")
            self.assertEqual((d.home / "output").read_text(), "verified\n")
            history = await d.call("timeline", id=sid)
            self.assertEqual([e["Answer"] for e in history if e["Kind"] == "permission"], ["Deny", "Allow"])
            self.assertEqual([e["Seq"] for e in history], list(range(1, len(history)+1)))
            await d.call("close", id=sid)
            await d.call("prompt", id=sid, text="Continue", fails=True)

    async def test_cancel_does_not_dispatch_pending_write(self):
        async with Daemon(agent=AGENT) as d:
            await ready(d)
            sid = await d.call("openSession", session={"Agent": "codex", "Prompt": "Prepare output"})
            request = (await session(d, "waiting"))["Pending"]["ID"]
            await d.call("cancel", id=sid)
            self.assertEqual((await session(d, "idle"))["StopReason"], "cancelled")
            await d.call("answer", id=sid, request_id=request, option_id="yes", fails=True)
            self.assertFalse((d.home / "output").exists())

    async def test_abrupt_exit_reaps_mounted_process_before_unlock(self):
        async with Daemon(agent=AGENT) as d:
            await ready(d)
            sid = await d.call("openSession", session={"Agent": "codex", "Prompt": "Prepare output"})
            await session(d, "waiting")
            worker = int((d.home / "worker.pid").read_text())
            cache = "Library/Caches" if sys.platform == "darwin" else ".cache"
            path = d.home / cache / "Orb" / "acp-session-locks" / (hashlib.sha256(sid.encode()).hexdigest()+".lock")
            with path.open("rb") as lock:
                with self.assertRaises(BlockingIOError):
                    fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
                await d.cancel_reader()
                d.proc.kill()
                self.assertEqual(await d.proc.wait(), -signal.SIGKILL)
                d.crashed = True
                async with asyncio.timeout(5):
                    while True:
                        try:
                            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
                            break
                        except BlockingIOError:
                            await asyncio.sleep(0.01)
                with self.assertRaises(ProcessLookupError):
                    os.kill(worker, 0)
                self.assertFalse((d.home / "output").exists())

    async def test_user_turn_through_model_goal_branch_and_receipt(self):
        calls = []
        text = "Ask Codex to prepare output"
        async def model(req):
            names = {x["function"]["name"] for x in req.get("tools", [])}
            past = [m for m in req["messages"] if m["role"] == "tool"]
            calls.append(len(calls))
            if "open_goal" in names:
                if not past:
                    return tool("open_goal", {"title": "Prepare output", "brief": text}, len(calls))
                if len(past) == 1:
                    return tool("dispatch_agent", {"agent": "codex", "instruction": "Prepare output", "branch": {"title": "Prepare"}}, len(calls))
                result = json.loads(past[-1]["content"])
                return {"role": "assistant", "content": result.get("report", "Unavailable")}
            if "spawn_thinking" in names and not past:
                return tool("spawn_thinking", {"mode": "work", "request": text, "action": {"objective": text, "worker": "codex"}}, len(calls))
            return {"role": "assistant", "content": "Requested."}

        async with Daemon(agent=AGENT, model=model) as d:
            await ready(d)
            await d.call("say", text=text)
            pending = await session(d, "waiting")
            self.assertFalse((d.home / "output").exists())
            self.assertNotEqual(d.state["Tasks"][0]["State"], "completed")
            await d.call("interrupt")
            await d.call("answer", id=pending["ID"], request_id=pending["Pending"]["ID"], option_id="yes")
            state = await d.wait(lambda v: v["Tasks"] and v["Tasks"][0]["State"] in ("completed", "failed"))
            task = state["Tasks"][0]
            self.assertEqual(task["State"], "completed", task)
            self.assertEqual(task["Sessions"], [pending["ID"]])
            self.assertEqual((d.home / "output").read_text(), "verified\n")
            self.assertEqual(task["Result"], "Written")
            with sqlite3.connect(d.data / "orb.db") as db:
                self.assertEqual(db.execute("select count(*) from work_results where receipt=?", (task["ID"],)).fetchone()[0], 1)
            self.assertEqual(len(list((d.data / "surfaces" / "goals").glob("*/goal.xml"))), 1)


if __name__ == "__main__":
    unittest.main(verbosity=2)
