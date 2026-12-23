"""Exercise two disposable Compose projects using already built local images."""
import argparse
import json
import os
from pathlib import Path
import secrets
import socket
import subprocess
import time
from urllib.request import Request, urlopen
import uuid

ROOT = Path(__file__).resolve().parent.parent
UPLOADS = "/var/lib/go-web/uploads"
# Asynq 0.26 key names. Pause consumption only inside the disposable project.
QUEUE = "asynq:{drill:scheduled-task}:"


def require(ok, message):
    if not ok:
        raise RuntimeError(message)


def wait_for(check, message):
    for _ in range(60):
        if check():
            return
        time.sleep(0.5)
    raise RuntimeError(message)


class Stack:
    def __init__(self, env):
        name = "goweb-drill-" + uuid.uuid4().hex[:16]
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        self.env = dict(env, COMPOSE_PROJECT_NAME=name, API_PORT=str(port))
        self.url = f"http://127.0.0.1:{port}"
        self.name = name

    def compose(self, *args, data=b"", image=None):
        env = self.env.copy()
        if image:
            env["GO_WEB_IMAGE"] = image
        return subprocess.run(
            ["docker", "compose", "-p", self.name, "-f", "deploy/compose.yaml", *args],
            cwd=ROOT, env=env, input=data, stdout=subprocess.PIPE, check=True, timeout=150,
        ).stdout

    def sql(self, statement):
        return self.compose("exec", "-T", "postgres", "psql", "-XAt", "-v", "ON_ERROR_STOP=1",
                            "-U", "owner", "-d", "drill", "-c", statement).decode().strip()

    def redis(self, *args):
        return self.compose("exec", "-T", "redis", "redis-cli", "-n", "1", *args).decode().strip()

    def volume(self, service, directory, archive=None):
        mode = "c" if archive is None else "x"
        return self.compose("run", "--rm", "-T", "--no-deps", "--entrypoint", "tar", service,
                            "-C", directory, "-" + mode + "f", "-", *([] if archive else ["."]),
                            data=archive or b"")

    def http(self, path, token="", body=None, headers=None):
        headers = dict(headers or {})
        if token:
            headers["Authorization"] = "Bearer " + token
        if isinstance(body, dict):
            headers["Content-Type"] = "application/json"
            body = json.dumps(body).encode()
        with urlopen(Request(self.url + path, body, headers), timeout=8) as res:
            if path.startswith("/api/file/download/"):
                return res.read()
            data = json.load(res)
            if path.startswith("/api-docs"):
                return data
            require(data["success"], "unexpected HTTP failure")
            return data["data"]

    def released(self):
        require(self.sql("SELECT count(*) FROM snowflake_nodes WHERE owner_token IS NOT NULL "
                         "OR released_at IS NULL") == "0", "process still holds a node")
        return dict(json.loads(self.sql("SELECT json_object_agg(worker_id, reserved_until) FROM snowflake_nodes")))


def rehearse(src, dest, previous):
    for attempt in range(2):
        out = subprocess.check_output(["make", "up", "BUILD=0", "SEED=1"],
                                      cwd=ROOT, env=src.env, timeout=180)
        require(f"applied={1-attempt}".encode() in out, "unexpected migration count")
        require((b'"initialized":true' if attempt == 0 else b'"initialized":false') in out,
                "unexpected seed result")
    require(src.sql("SELECT count(*) FROM pg_tables WHERE schemaname='public' AND "
                    "tablename <> 'goose_db_version'") == "25", "schema mismatch")
    require(src.sql("SELECT NOT rolsuper AND NOT rolcreatedb AND NOT rolcreaterole "
                    "AND NOT has_schema_privilege(rolname,'public','CREATE') "
                    "AND NOT has_table_privilege(rolname,'goose_db_version','UPDATE') "
                    "AND NOT has_table_privilege(rolname,'snowflake_nodes','DELETE') "
                    "FROM pg_roles WHERE rolname='go_web_runtime'") == "t", "runtime grants")
    require(src.sql("SELECT count(*) FROM users") == "1", "unexpected production accounts")
    print("PASS migrations, grants, repeated production seed and healthy containers", src.url, flush=True)
    spec = src.http("/api-docs-json")
    require(sum(map(len, spec["paths"].values())) == 100, "OpenAPI operation count")
    token = src.http("/api/auth/login", body={"username": "super_admin",
                     "password": src.env["SEED_SUPER_ADMIN_PASSWORD"]})["accessToken"]
    sample = b"private volume recovery fixture"
    body = (b'--drill\r\nContent-Disposition: form-data; name="file"; filename="test.txt"\r\n'
            b"Content-Type: text/plain\r\n\r\n" + sample + b"\r\n--drill--\r\n")
    path = src.http("/api/file/upload", token, body,
                    {"Content-Type": "multipart/form-data; boundary=drill"})["url"]

    def verify(stack):
        require(stack.http("/api/auth/me", token)["username"] == "super_admin", "lost session")
        require(stack.http(path, token) == sample, "private file changed")

    src.compose("restart", "api", "worker")
    src.compose("up", "-d", "--no-build", "--wait", "api", "worker")
    verify(src)
    task = src.http("/api/scheduled-task", token, {"name": "restore", "handlerKey": "system.health-check",
                    "cronExpression": "30 3 * * *", "timezone": "Asia/Singapore", "status": 0})
    require(src.redis("SET", QUEUE+"paused", "1") == "OK", "pause test queue")
    run = src.http("/api/scheduled-task/"+task["id"]+"/run", token, b"",
                   {"Idempotency-Key": str(uuid.uuid4())})
    wait_for(lambda: src.redis("LINDEX", QUEUE+"pending", "0") == run["bullJobId"], "delivery missing")
    src.compose("stop", "api", "worker")
    before = src.released()
    dump = src.compose("exec", "-T", "postgres", "pg_dump", "-U", "owner", "-Fc", "drill")
    src.compose("stop", "redis")
    uploads = src.volume("api", UPLOADS)
    aof = src.volume("redis", "/data")
    print("PASS restart, session, private download, stopped writers and captured queued job", flush=True)

    # Advance only the API reservation after the backup. No user writes.
    src.compose("up", "-d", "--wait", "--no-build", "api")
    src.compose("stop", "api")
    final = src.released()
    require(final["1"] > before["1"] and final["2"] == before["2"], "stale snapshot simulation")
    src.compose("stop", "postgres", "redis")
    require(not src.compose("ps", "-q", "--status", "running").strip(), "old primary not fenced")

    dest.compose("up", "-d", "--wait", "postgres")
    dest.compose("exec", "-T", "postgres", "pg_restore", "--exit-on-error", "--no-acl",
                 "--no-owner", "-U", "owner", "-d", "drill", data=dump)
    dest.compose("run", "--rm", "-T", "--no-deps", "grants", data=(ROOT/"deploy/runtime.sql").read_bytes())
    dest.volume("api", UPLOADS, uploads)
    dest.volume("redis", "/data", aof)
    restored = dest.released()
    require(restored == before, "incorrect restored reservations")
    unsafe = {node for node, limit in final.items() if restored.get(node, -1) < limit}
    require(unsafe == {"1"} and "4" not in final and "4" not in restored, "unexpected node history")
    dest.env["API_NODE_ID"] = "4"
    dest.compose("up", "-d", "--wait", "redis")
    require(dest.redis("LINDEX", QUEUE+"pending", "0") == run["bullJobId"], "Redis AOF mismatch")
    print("PASS old primary fenced, restored SQL, uploads and Redis, refused stale API node 1", flush=True)

    dest.compose("up", "-d", "--wait", "--no-build", "api", image=previous)
    verify(dest)
    dest.compose("stop", "api")
    rollback = dest.released()
    require(rollback["4"] > 0 and rollback["1"] == before["1"], "unsafe rollback reservation")
    dest.redis("DEL", QUEUE+"paused")
    dest.compose("up", "-d", "--wait", "--no-build", "api", "worker")
    verify(dest)
    wait_for(lambda: dest.http("/api/scheduled-task-run/"+run["id"], token)["status"] == "SUCCESS",
             "restored worker failed to complete pending task")
    record = dest.http("/api/scheduled-task-run/"+run["id"], token)
    require(record["attemptCount"] == 1 and record["output"]["status"] == "healthy", "duplicate delivery")
    dest.compose("stop", "api", "worker")
    after = dest.released()
    require(after["4"] > rollback["4"] and after["2"] > final["2"] and after["1"] == before["1"],
            "reservation regressed or stale node used")
    print("PASS previous API rollback, forward rollout, single completion, graceful release", flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--image", required=True)
    parser.add_argument("--previous-api", required=True)
    args = parser.parse_args()
    images = {subprocess.check_output(["docker", "image", "inspect", "--format", "{{.Id}}", tag])
              for tag in (args.image, args.previous_api)}
    require(len(images) == 2, "two different local images are required")
    env = {k: v for k, v in os.environ.items() if k in ("PATH", "HOME", "DOCKER_CONFIG", "TMPDIR")}
    env.update(GO_WEB_IMAGE=args.image, APP_ENV="production", COMPOSE_DISABLE_ENV_FILE="1",
               POSTGRES_USER="owner", POSTGRES_DB="drill", POSTGRES_PASSWORD=secrets.token_hex(24),
               RUNTIME_DB_PASSWORD=secrets.token_hex(24), JWT_SECRET=secrets.token_hex(32),
               JWT_REFRESH_SECRET=secrets.token_hex(32), REDIS_PREFIX="drill",
               SEED_SUPER_ADMIN_EMAIL="admin@example.org", SEED_SUPER_ADMIN_PASSWORD="Drill9-"+secrets.token_hex(16))
    src, dest = Stack(env), Stack(env)
    try:
        rehearse(src, dest, args.previous_api)
    finally:
        for stack in (dest, src):
            stack.compose("down", "--volumes")


if __name__ == "__main__":
    main()
