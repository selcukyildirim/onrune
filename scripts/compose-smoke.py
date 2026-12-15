"""Disposable test only: asserts a verified simulated action survives restart."""
import json
import os
import sys
import time
import urllib.request
import uuid

origin = f"http://127.0.0.1:{int(os.environ['ONRUNE_PORT'])}"
auth = f"Bearer {os.environ['ONRUNE_TEST_TOKEN']}"

def call(path, payload=None):
    req = urllib.request.Request(origin + path,
        data=None if payload is None else json.dumps(payload).encode(),
        headers={"Authorization": auth, "Content-Type": "application/json",
                 "Idempotency-Key": uuid.uuid4().hex})
    with urllib.request.urlopen(req, timeout=5) as response:
        return json.load(response)

def wait_ready():
    for _ in range(30):
        try:
            if call("/readyz") == {"status": "ready"}:
                return
        except OSError:
            time.sleep(1)
    raise RuntimeError("app never became ready")

wait_ready()
if sys.argv[1] == "create":
    state = call("/v1/sessions", {"project": "default", "goal": "workspace_ready"})
    path = "/v1/sessions/" + state["id"]
    assert state["simulation"] and state["step"]["kind"] == "ask", state
    state = call(path + "/message", {"version": state["version"], "field": "company", "value": "Synthetic Co"})
    state = call(path + "/advance", {"version": state["version"]})
    assert state["step"]["kind"] == "complete", state
    print(state["id"])
else:
    state = call("/v1/sessions/" + sys.stdin.read().strip())
    assert state["step"]["kind"] == "complete" and state["simulation"], state
    print("Readiness, API flow and PostgreSQL resume after restart passed")
