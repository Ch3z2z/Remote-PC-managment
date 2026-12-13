"""Exercise the local Station stack with a simulated diagnostic agent."""

import io
import json
import os
import urllib.error
import urllib.request
import uuid
import zipfile
from datetime import datetime, timedelta, timezone
from http.cookiejar import CookieJar

ORIGIN = os.environ.get("PUBLIC_URL", "http://localhost:8080")
BASE = os.environ.get("RMM_BASE", ORIGIN)
BROWSER = {"Origin": ORIGIN, "X-RMM-Browser": "1"}


def request(method, path, body=None, headers=None):
    data = None if body is None else json.dumps(body).encode()
    return urllib.request.Request(
        BASE + path,
        data=data,
        headers={"Content-Type": "application/json", **(headers or {})},
        method=method,
    )


def call(method, path, body=None, headers=None, status=200, opener=urllib.request):
    send = urllib.request.urlopen if opener is urllib.request else opener.open
    try:
        with send(request(method, path, body, headers), timeout=10) as response:
            assert response.status == status, (path, response.status, status)
            return json.load(response)
    except urllib.error.HTTPError as error:
        if error.code == status:
            error.close()
            return None
        raise


def main():
    credentials = {
        "username": os.environ.get("ADMIN_USER", "admin"),
        "password": os.environ["ADMIN_PASSWORD"],
    }
    login = "/api/v1/auth/login"
    logout = "/api/v1/auth/logout"
    me = "/api/v1/auth/me"
    cookie_jar = CookieJar()
    browser = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(cookie_jar))
    call("POST", login, credentials, {**BROWSER, "Origin": "https://invalid.example"}, 403, browser)
    assert "access_token" not in call("POST", login, credentials, BROWSER, opener=browser)
    assert call("GET", me, opener=browser)["role"] == "admin"
    call("POST", logout, {}, status=403, opener=browser)

    downloads = "/api/v1/agent-downloads/"
    bundles = "/api/v1/agent-bundles/"
    call("GET", downloads + "linux-amd64", status=401)
    call("POST", bundles + "linux-amd64", {}, BROWSER, status=401)
    call("POST", bundles + "linux-amd64", {}, {**BROWSER, "Origin": "https://invalid.example"}, status=403, opener=browser)
    enrollment_tokens = []
    for target, filename, magic in (
        ("windows-amd64", "station-agent.exe", b"MZ"),
        ("linux-amd64", "station-agent", b"\x7fELF"),
    ):
        with browser.open(request("GET", downloads + target), timeout=10) as binary:
            assert binary.headers.get_filename() == filename
            assert binary.read(len(magic)) == magic
        with browser.open(request("POST", bundles + target, {}, BROWSER), timeout=15) as response:
            assert response.headers.get_filename() == f"station-agent-{target}.zip"
            assert "no-store" in response.headers["Cache-Control"]
            with zipfile.ZipFile(io.BytesIO(response.read())) as archive:
                assert archive.namelist() == [filename, "station-agent.json", "START.txt"]
                assert (archive.getinfo(filename).external_attr >> 16) & 0o111
                assert (archive.getinfo("station-agent.json").external_attr >> 16) & 0o777 == 0o600
                with archive.open(filename) as executable:
                    header = executable.read(512)
                    assert header.startswith(magic)
                    if target == "windows-amd64":
                        offset = int.from_bytes(header[0x3C:0x40], "little")
                        assert header[offset:offset+4] == b"PE\x00\x00"
                        subsystem = offset + 24 + 68
                        assert int.from_bytes(header[subsystem:subsystem+2], "little") == 2  # Windows GUI
                config = json.loads(archive.read("station-agent.json"))
                assert config["server_url"] == ORIGIN
                assert len(config["enrollment_token"]) == 64
                enrollment_tokens.append(config["enrollment_token"])
    assert len(set(enrollment_tokens)) == 2

    api_login = call("POST", login, credentials)
    user = {"Authorization": "Bearer " + api_login["access_token"]}
    suffix = uuid.uuid4().hex[:8]
    registration = {"hostname": "smoke-" + suffix, "os_info": {}, "protocol_version": 2}
    enrollment_header = {"X-Enrollment-Token": enrollment_tokens[-1]}
    register = "/api/v1/agents/register"
    agent = call("POST", register, registration, enrollment_header, 201)
    call("POST", register, registration, enrollment_header, 401)
    agent_id = agent["agent_id"]
    agent_path = f"/api/v1/agents/{agent_id}"
    agent_headers = {"X-Agent-ID": agent_id, "X-Agent-Token": agent["token"]}

    with browser.open(request("GET", "/api/v1/events"), timeout=10) as stream:
        assert stream.headers.get_content_type() == "text/event-stream"
        assert stream.readline().strip() == b"event: resync"
        assert stream.readline().strip() == b"data: {}"
        assert not stream.readline().strip()
        sample = {"cpu_usage": 100, "mem_usage": 34, "disk_total_gb": 100, "disk_free_gb": 50}
        call("POST", agent_path + "/heartbeat", {"sysinfo": sample}, agent_headers)
        event = stream.readline().decode().removeprefix("data: ")
        assert json.loads(event) == {"type": "agent.online", "id": agent_id}

    assert call("GET", agent_path, headers=user)["status"] == "online"
    assert call("GET", agent_path + "/telemetry/latest", headers=user)["cpu_usage"] == 100
    assert call("GET", agent_path + "/telemetry/history", headers=user)[0]["mem_usage"] == 34
    alerts = call("GET", "/api/v1/alerts", headers=user)
    cpu_alert = next(x for x in alerts if x["agent_id"] == agent_id and x["metric"] == "cpu")
    call("POST", f"/api/v1/alerts/{cpu_alert['id']}/ack", {}, user)

    group = call("POST", "/api/v1/groups", {"name": "smoke-" + suffix}, user)
    group_path = f"/api/v1/groups/{group['id']}"
    call("PUT", group_path + f"/agents/{agent_id}", headers=user)
    assert call("GET", group_path + "/members", headers=user) == [agent_id]

    jobs = "/api/v1/jobs"
    new_job = {"kind": "health_check", "group_ids": [group["id"]]}
    job_headers = {**user, "Idempotency-Key": str(uuid.uuid4())}
    job = call("POST", jobs, new_job, job_headers)["id"]
    assert call("POST", jobs, new_job, job_headers)["id"] == job
    later = {**new_job, "run_at": (datetime.now(timezone.utc) + timedelta(hours=1)).isoformat()}
    later_job = call("POST", jobs, later, {**user, "Idempotency-Key": str(uuid.uuid4())})["id"]
    claim = "/api/v2/agent/jobs/claim"
    lease = call("POST", claim, {}, agent_headers)
    assert lease["job_id"] == job
    assert call("POST", claim, {}, agent_headers) is None
    update = f"/api/v2/agent/jobs/{lease['target_id']}/state"
    for state in ("running", "succeeded"):
        call("POST", update, {"lease_id": lease["lease_id"], "state": state, "result": {"simulated": True}}, agent_headers)
    history = call("GET", f"{jobs}/{job}/history", headers=user)
    assert [entry["state"] for entry in history] == ["queued", "leased", "running", "succeeded"]

    call("DELETE", agent_path, headers=user)
    assert call("GET", f"{jobs}/{later_job}", headers=user)["targets"][0]["state"] == "cancelled"
    call("POST", agent_path + "/heartbeat", {}, agent_headers, 401)
    call("POST", logout, {}, BROWSER, opener=browser)
    call("GET", me, status=401, opener=browser)
    call("POST", logout, {}, user)
    call("GET", me, headers=user, status=401)
    print("Station smoke test passed")


if __name__ == "__main__":
    main()
