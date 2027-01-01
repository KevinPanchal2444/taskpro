#!/usr/bin/env bash
# Creates one task and prints its key. Needs curl and jq.
# Set before: SERVER (https://tasks.example.com), WORKSPACE (its id), TOKEN, PROJECT (its key, such as OPS).
set -euo pipefail
api="$SERVER/api/v1/workspaces/$WORKSPACE"
project=$(curl -sSf "$api/projects" -H "Authorization: Bearer $TOKEN" | jq -r --arg key "$PROJECT" '.items[] | select(.key == $key) | .id')
jq -n --arg project "$project" '{project_id: $project, title: "Replace the water filter", due_date: "2027-03-01"}' |
  curl -sSf "$api/tasks" -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" -d @- |
  jq -r '.key'
