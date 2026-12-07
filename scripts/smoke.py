#!/usr/bin/env python3
"""Exercise the local Compose demo; requires ALLOW_PRIVATE_DESTINATIONS=true."""
import json
import os
import time
import urllib.error
import urllib.request
import uuid

BASE = os.environ.get("KNOXA_URL", "http://127.0.0.1:8080")
KEY = os.environ.get("API_KEY", "local-development-key-change-me-123456")

def request(method, path, body=None, key=None):
    headers = {"Authorization": "Bearer " + KEY, "Content-Type": "application/json"}
    if key:
        headers["Idempotency-Key"] = key
    payload = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(BASE + path, data=payload, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=5) as response:
            return response.status, json.load(response)
    except urllib.error.HTTPError as error:
        return error.code, json.load(error)

_, ok = request("POST", "/api/v1/endpoints", {"url": "http://demo:8081/webhook"})
_, fail = request("POST", "/api/v1/endpoints", {"url": "http://demo:8081/webhook?mode=fail"})
key = str(uuid.uuid4())
body = {"type": "demo.created", "data": {"message": "hello"}}
status, event = request("POST", "/api/v1/events", body, key)
assert status == 202, (status, event)
assert request("POST", "/api/v1/events", body, key)[1]["id"] == event["id"]
assert request("POST", "/api/v1/events", {"type": "changed", "data": {}}, key)[0] == 409
for _ in range(25):
    _, result = request("GET", "/api/v1/deliveries")
    deliveries = {d["endpoint_id"]: d for d in result["items"] if d["event_id"] == event["id"]}
    if ok["id"] in deliveries and fail["id"] in deliveries:
        if deliveries[ok["id"]]["status"] == "succeeded" and deliveries[fail["id"]]["attempts"] >= 2:
            break
    time.sleep(1)
else:
    raise SystemExit("delivery or retry did not complete in time")
print("Success: delivery succeeded, 503 retried, idempotency and conflict verified.")
print("Event:", event["id"], "failed delivery:", deliveries[fail["id"]]["id"])
