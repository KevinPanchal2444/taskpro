#!/usr/bin/env bash
# Creates one task and prints its key. Needs curl and jq.
# Set before: SERVER (https://tasks.example.com), WORKSPACE (its id), TOKEN, PROJECT (its key, such as OPS).
set -euo pipefail
api="$SERVER/api/v1/workspaces/$WORKSPACE"
project="" cursor=""
while true; do # the list comes in pages
  page=$(curl -sSf "$api/projects?cursor=$cursor" -H "Authorization: Bearer $TOKEN")
  project=$(jq -r --arg key "$PROJECT" '.items[] | select(.key == $key) | .id' <<<"$page")
  cursor=$(jq -r '.next_cursor // empty' <<<"$page")
  if [ -n "$project" ]; then break; fi
  if [ -z "$cursor" ]; then echo "There is no project $PROJECT" >&2; exit 1; fi
done
jq -n --arg project "$project" '{project_id: $project, title: "Replace the water filter", due_date: "2027-03-01"}' |
  curl -sSf "$api/tasks" -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" -d @- |
  jq -r '.key'
