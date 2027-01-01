# Creates a task for each line of tasks.csv, which has the columns title, due_date (2027-03-01) and priority (0 to 4).
# Runs in Windows PowerShell 5.1 and in PowerShell 7. In Excel, save the table as "CSV UTF-8".
# Set before: $env:SERVER (https://tasks.example.com), $env:WORKSPACE (its id), $env:TOKEN, $env:PROJECT (its key, such as OPS).
$ErrorActionPreference = 'Stop'
$api = "$env:SERVER/api/v1/workspaces/$env:WORKSPACE"
$headers = @{ Authorization = "Bearer $env:TOKEN" }

$cursor = ''
do { # the list comes in pages
    $page = Invoke-RestMethod "$api/projects?cursor=$cursor" -Headers $headers
    $project = $page.items | Where-Object key -eq $env:PROJECT
    $cursor = $page.next_cursor
} until ($project -or -not $cursor)
if (-not $project) { throw "There is no project $env:PROJECT" }
foreach ($line in Import-Csv tasks.csv -Encoding UTF8) {
    $task = @{ project_id = $project.id; title = $line.title; priority = [int]$line.priority }
    if ($line.due_date) { $task.due_date = $line.due_date }
    # As bytes, because Windows PowerShell would otherwise spoil letters with accents.
    $body = [Text.Encoding]::UTF8.GetBytes((ConvertTo-Json $task))
    $made = Invoke-RestMethod "$api/tasks" -Method Post -Headers $headers -ContentType 'application/json' -Body $body
    "$($made.key) $($line.title)"
}
