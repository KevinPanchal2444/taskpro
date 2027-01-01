# Creates a task for each line of tasks.csv, which has the columns title, due_date (2027-03-01) and priority (0 to 4).
# Needs Python 3.9 and nothing else. In Excel, save the table as "CSV UTF-8".
# Set before: SERVER (https://tasks.example.com), WORKSPACE (its id), TOKEN, PROJECT (its key, such as OPS).
import csv, hashlib, json, os, time, urllib.error, urllib.request

api = f"{os.environ['SERVER']}/api/v1/workspaces/{os.environ['WORKSPACE']}"


def ask(method, path, body=None, key=None):
    headers = {"Authorization": f"Bearer {os.environ['TOKEN']}", "Content-Type": "application/json"}
    if key:
        headers["Idempotency-Key"] = key
    data = None if body is None else json.dumps(body).encode()
    while True:
        try:
            with urllib.request.urlopen(urllib.request.Request(api + path, data, headers, method=method)) as answer:
                return json.load(answer)
        except urllib.error.HTTPError as fault:
            if fault.code not in (429, 503):  # too many requests, or the server is busy
                raise SystemExit(f"{fault.code}: {fault.read().decode()}")
            time.sleep(int(fault.headers.get("Retry-After", 1)))


def project_with(key):
    cursor = ""
    while cursor is not None:  # the list comes in pages
        page = ask("GET", f"/projects?cursor={cursor}")
        for project in page["items"]:
            if project["key"] == key:
                return project["id"]
        cursor = page["next_cursor"]
    raise SystemExit(f"There is no project {key}")


project = project_with(os.environ["PROJECT"])
with open("tasks.csv", encoding="utf-8-sig", newline="") as table:
    for number, line in enumerate(csv.DictReader(table), 2):
        task = {"project_id": project, "title": line["title"], "due_date": line["due_date"] or None, "priority": int(line["priority"] or 0)}
        # The same line gives the same key, so a second run on the same day creates nothing twice.
        key = hashlib.sha256(f"{number} {line}".encode()).hexdigest()
        print(ask("POST", "/tasks", task, key)["key"], line["title"])
