# Automation CR, reports, skill copies, app links

Simplified Chinese overview of this fork, with the CR flowchart: [docs/zh-CN/flows.md](../zh-CN/flows.md).

OhoPinky copies imported skills into `~/Library/Application Support/OhoPinky/skills/<id>/` and runs the copy. A `skills.json` that still lists `roots` is migrated on the next launch. A root that is missing stays in the file with an error. A second launch does not copy again. Disabled skills stay disabled. Sync from source copies that folder again.

Remote MCP listens on every interface when the address is loopback, so GitLab can reach it. The URL shown in Settings stays the address that was typed. `run_agent_task` results include `report_url` once the task ends (`done`, error, or cancelled). The page is `http://<host>:7465/reports/<task-id>/?t=<token>`. The same Bearer token as MCP also opens it. Pages are stored under `reports/` in the app data directory.

Automation CR is in the sidebar between Browser and Settings. Several GitLabs can be saved, each with an address and an access token. A project belongs to one of them and does not store that token again. Saving a GitLab does not remove projects, webhook secrets, chosen phones or past runs. Test apps are chosen from App routes (`app_ids`); an older `app_id` is copied into that list. A project has code-review and automated-test switches, required flows, a webhook secret (copy and regenerate), and the webhook URL. The same URL is under Settings › Agents › Remote agents. GitLab should POST to `http://<reachable-host>:<port>/gitlab/hooks` with `X-Gitlab-Token` and turn SSL verification off for HTTP. The handler answers 200 before it fetches the merge request, runs the in-app model, writes a report, and comments on the merge request. Close, merge, and note hooks do not start a run. Retries with the same event UUID, or the same project, merge request, action, and commit, do not start a second run.

Settings › Automation › App routes can add, edit, and delete in-app links on a package that is already saved. Those apps and links are in the in-app model's first message, the same way notes are.

Every enabled skill is available to Ask Pinky, Automation CR, and automated tests. There is no per-skill scenario tag. An older `skills.json` may still contain `code_review` or `code_review_set`; those keys are ignored and left out the next time the file is saved.
