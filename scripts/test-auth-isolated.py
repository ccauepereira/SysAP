#!/usr/bin/env python3
"""Test authentication on owned, disposable PostgreSQL and GoTrue.

Requires Docker and Python 3. No existing .env, volume, port or stack is used.
Images must be downloaded before the internal network is used. No real recipients
or provider credentials are available. Resources are removed even on failure.
"""
import base64
import hashlib
import hmac
import json
import os
from pathlib import Path
import subprocess
import tempfile
import time
import uuid

ROOT = Path(__file__).resolve().parent.parent
GO = "golang:1.26.5"
POSTGRES = "postgres:17-alpine@sha256:f9cf3e1f0066f0eb0c48707d864f0ac5941e9ff454a072077d97a4d278d07d73"
AUTH = "supabase/gotrue:v2.186.0@sha256:f2112b9289422f205df4ea15b8b550d425ae42528ea54521faa32cc7b62490de"


def capture(*args, **kwargs):
    return subprocess.run(args, check=True, stdout=subprocess.PIPE,
                          stderr=subprocess.PIPE, **kwargs).stdout.decode().strip()


def env_file(path, values):
    path.write_text("\n".join(k + "=" + v for k, v in values.items()))
    path.chmod(0o600)


def main():
    name = "sysap-auth-test-" + uuid.uuid4().hex[:12]
    with tempfile.TemporaryDirectory(prefix="sysap-auth-test-") as temporary:
        work = Path(temporary)
        # Build/download outside the isolated network; mount only source and a
        # dedicated cache. Do not inherit the host's application environment.
        go = ["docker", "run", "--rm", "--user", f"{os.getuid()}:{os.getgid()}",
              "-v", f"{ROOT / 'apps/api'}:/workspace/apps/api:ro",
              "-v", f"{ROOT / 'infra'}:/workspace/infra:ro", "-v", f"{work}:/verification",
              "-e", "GOMODCACHE=/verification/modules", "-e", "GOCACHE=/verification/cache",
              "-w", "/workspace/apps/api"]
        subprocess.run(go + [GO, "go", "mod", "download"], check=True)
        try:
            capture("docker", "network", "create", "--internal", "--label", f"sysap.auth-test={name}", name)
            capture("docker", "run", "-d", "--name", name + "-db", "--label", f"sysap.auth-test={name}",
                    "--network", name, "--network-alias", "db", "--tmpfs", "/var/lib/postgresql/data",
                    "-e", "POSTGRES_PASSWORD=synthetic-disposable-only", POSTGRES)
            for attempt in range(60):
                try:
                    capture("docker", "exec", name + "-db", "pg_isready", "-U", "postgres")
                    break
                except subprocess.CalledProcessError:
                    time.sleep(0.5)
            else:
                raise RuntimeError("disposable PostgreSQL not ready")
            def sql(data):
                return capture("docker", "exec", "-i", name + "-db", "psql", "-U", "postgres",
                               "-v", "ON_ERROR_STOP=1", input=data)
            sql(b"create role anon; create role authenticated; create role service_role; create schema auth; "
                b"alter role postgres set search_path=auth,public;")
            secret = uuid.uuid4().hex + uuid.uuid4().hex
            env_file(work / "auth.env", {
                "GOTRUE_API_HOST": "0.0.0.0", "GOTRUE_API_PORT": "9999",
                "API_EXTERNAL_URL": "http://localhost:9999", "GOTRUE_DB_DRIVER": "postgres",
                "GOTRUE_DB_DATABASE_URL": "postgres://postgres:synthetic-disposable-only@db:5432/postgres?sslmode=disable",
                "GOTRUE_DB_NAMESPACE": "auth", "GOTRUE_SITE_URL": "http://localhost:3000",
                "GOTRUE_JWT_SECRET": secret, "GOTRUE_JWT_ADMIN_ROLES": "service_role",
                "GOTRUE_JWT_AUD": "authenticated", "GOTRUE_DISABLE_SIGNUP": "true",
                "GOTRUE_EXTERNAL_EMAIL_ENABLED": "true", "GOTRUE_MAILER_AUTOCONFIRM": "true",
                "GOTRUE_EXTERNAL_PHONE_ENABLED": "false", "GOTRUE_SMS_AUTOCONFIRM": "false",
            })
            capture("docker", "run", "-d", "--name", name + "-auth", "--label", f"sysap.auth-test={name}",
                    "--network", name, "--env-file", str(work / "auth.env"), AUTH)
            # Wait for Auth's own migrations without exposing a port or attaching
            # either service to a network with an external route.
            for attempt in range(60):
                if sql(b"select to_regclass('auth.identities') is not null;").splitlines()[2].strip() == "t":
                    break
                time.sleep(0.5)
            else:
                raise RuntimeError("disposable Auth migrations not ready")
            time.sleep(1)
            for migration in sorted((ROOT / "infra/supabase/migrations").glob("*.sql")):
                sql(migration.read_bytes())
            b64 = lambda value: base64.urlsafe_b64encode(value).rstrip(b"=")
            body = b64(b'{"alg":"HS256","typ":"JWT"}') + b"." + b64(json.dumps({
                "role": "service_role", "iss": "supabase", "exp": int(time.time()) + 3600,
            }).encode())
            key = (body + b"." + b64(hmac.new(secret.encode(), body, hashlib.sha256).digest())).decode()
            env_file(work / "test.env", {
                "SYSAP_ENV": "test", "SYSAP_SUPABASE_AUTH_URL": "http://127.0.0.1:9999",
                "SYSAP_SUPABASE_SERVICE_ROLE_KEY": key,
                "SYSAP_TEST_DATABASE_URL": "postgres://postgres:synthetic-disposable-only@db:5432/postgres?sslmode=disable",

            })
            isolated = go + ["--network", "container:" + name + "-auth", "--env-file", str(work / "test.env")]
            print("Owned tmpfs PostgreSQL + real Auth, internal network, no published ports or external providers.", flush=True)
            subprocess.run(isolated + [GO, "go", "vet", "./..."], check=True)
            # Existing integration fixtures share this owned database; serialize packages.
            subprocess.run(isolated + [GO,
                                       "go", "test", "-p", "1", "-count=1", "./..."], check=True)
        finally:
            for resource in (name + "-auth", name + "-db"):
                subprocess.run(["docker", "rm", "-f", resource], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            subprocess.run(["docker", "network", "rm", name], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            # Go module cache directories are read-only; all are owned by this run.
            for directory, _, _ in os.walk(work):
                os.chmod(directory, 0o700)


if __name__ == "__main__":
    main()
