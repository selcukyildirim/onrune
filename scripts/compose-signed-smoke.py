"""Synthetic issuer and non-demo API/SSE checks for a disposable stack."""
import base64
import json
import os
from pathlib import Path
import subprocess
import sys
import time
import urllib.error
import urllib.request
import uuid

ISSUER = "https://onrune-smoke.invalid"
AUDIENCE = "onrune-smoke"
KID = "smoke"
ORIGIN = f"http://127.0.0.1:{int(os.environ.get('ONRUNE_PORT', '18084'))}"


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


HTTP = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect())


def check(condition, reason):
    if not condition:
        raise RuntimeError(reason)


def encode(data):
    return base64.urlsafe_b64encode(data).rstrip(b"=")


def compact(document):
    return json.dumps(document, separators=(",", ":")).encode()


def openssl(*args):
    return subprocess.check_output(["openssl", *map(str, args)])


def setup(directory):
    key = directory / "issuer.pem"
    openssl("genpkey", "-algorithm", "ED25519", "-out", key)
    public = openssl("pkey", "-in", key, "-pubout", "-outform", "DER")
    # Ed25519 SubjectPublicKeyInfo contains an uncompressed 32-byte public key.
    prefix = bytes.fromhex("302a300506032b6570032100")
    check(len(public) == len(prefix) + 32 and public.startswith(prefix), "invalid issuer public key")
    config = {
        "issuer": ISSUER, "audience": AUDIENCE, "keys": {KID: encode(public[len(prefix):]).decode()},
        "subjects": {"member": {"tenant": "smoke", "user": "member"},
                     "outsider": {"tenant": "other", "user": "member"}},
    }
    (directory / "access.json").write_bytes(compact(config))


def token(directory, subject, *, expired=False):
    now = int(time.time())
    issued = now - (240 if expired else 1)
    message = b".".join(map(encode, [
        compact({"alg": "EdDSA", "typ": "at+jwt", "kid": KID}),
        compact({"iss": ISSUER, "aud": AUDIENCE, "sub": subject, "iat": issued, "exp": issued + 180}),
    ]))
    payload = directory / "jwt-payload"
    payload.write_bytes(message)
    signature = openssl("pkeyutl", "-sign", "-rawin", "-inkey", directory / "issuer.pem", "-in", payload)
    return (message + b"." + encode(signature)).decode()


def request(path, bearer=None, payload=None):
    headers = {"Content-Type": "application/json", "Idempotency-Key": uuid.uuid4().hex}
    if bearer is not None:
        headers["Authorization"] = "Bearer " + bearer
    return urllib.request.Request(ORIGIN + path, None if payload is None else compact(payload), headers)


def call(path, bearer=None, payload=None, expected=200):
    try:
        response = HTTP.open(request(path, bearer, payload), timeout=5)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        check(response.status == expected, f"{path}: expected HTTP {expected}, got {response.status}")
        return json.load(response)


def wait_ready():
    deadline = time.monotonic() + 40
    while time.monotonic() < deadline:
        try:
            with HTTP.open(request("/readyz"), timeout=2) as response:
                if json.load(response) == {"status": "ready"}:
                    return
        except OSError:
            pass
        time.sleep(0.5)
    raise RuntimeError("non-demo app never became ready")


def event(stream):
    frame = {}
    while (line := stream.readline().decode().rstrip("\r\n")):
        key, value = line.split(": ", 1)
        frame[key] = value
    check(frame.get("event") == "session", "expected a streamed session event")
    state = json.loads(frame["data"])
    check(frame["id"] == str(state["version"]), "SSE version and event ID disagree")
    return state


def run(mode, directory):
    wait_ready()
    member = token(directory, "member")
    outsider = token(directory, "outsider")
    call("/v1/projects", expected=401)
    call("/v1/projects", token(directory, "member", expired=True), expected=401)
    if mode == "create":
        state = call("/v1/sessions", member, {"project": "default", "goal": "workspace_ready"})
        check(state["simulation"] is False and state["step"]["kind"] == "ask", "wrong deployment mode or initial step")
        path = "/v1/sessions/" + state["id"]
        call(path, outsider, expected=404)
        call(path + "/events", outsider, expected=404)
        with HTTP.open(request(path + "/events", member), timeout=8) as stream:
            check(stream.headers.get_content_type() == "text/event-stream", "response is not SSE")
            check(event(stream) == state, "initial SSE state differs from create")
            paused = call(path + "/pause", member, {"version": state["version"]})
            check(paused["step"]["kind"] == "paused", "session failed to pause")
            check(event(stream) == paused, "SSE did not report persisted pause")
        print(json.dumps({"id": paused["id"], "version": paused["version"]}))
    else:
        saved = json.loads((directory / "session.json").read_bytes())
        path = "/v1/sessions/" + saved["id"]
        call(path, outsider, expected=404)
        paused = call(path, member)
        check(paused["version"] == saved["version"] and paused["step"]["kind"] == "paused",
              "paused state did not persist across restart")
        resumed = call(path + "/resume", member, {"version": paused["version"]})
        check(resumed["simulation"] is False and resumed["version"] > paused["version"]
              and resumed["step"]["kind"] == "ask", "resume did not restore non-demo onboarding")
        with HTTP.open(request(path + "/events", member), timeout=8) as stream:
            check(event(stream) == resumed, "reconnected SSE did not report resumed session")
        print("Signed access, tenant isolation, SSE and PostgreSQL restart/resume passed")


if __name__ == "__main__":
    mode, directory_arg = sys.argv[1:]
    directory = Path(directory_arg)
    if mode == "setup":
        setup(directory)
    elif mode in {"create", "resume"}:
        run(mode, directory)
    else:
        raise SystemExit("expected setup, create or resume")
