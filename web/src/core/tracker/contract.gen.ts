// 由 scripts/gen-tracker-contract.mjs 從 api/tracker.yaml 產生，請勿手改（在 web 目錄執行 corepack pnpm run gen:api）。
export const trackerContract = {
  "kinds": [
    "bug",
    "improvement",
    "task"
  ],
  "categories": [
    "todo",
    "doing",
    "review",
    "returned",
    "closed"
  ],
  "roles": [
    "member",
    "qa",
    "pm",
    "producer",
    "admin"
  ],
  "ranks": [
    "V",
    "S",
    "A",
    "B",
    "C"
  ],
  "scopes": [
    "open",
    "late",
    "severe",
    "soon"
  ],
  "sorts": [
    "kind",
    "-kind",
    "number",
    "-number",
    "state",
    "-state",
    "assignee",
    "-assignee",
    "reviewer",
    "-reviewer",
    "priority",
    "-priority",
    "due",
    "-due"
  ],
  "priorities": [
    "high",
    "normal",
    "low"
  ],
  "fields": [
    "title",
    "body",
    "steps",
    "actual",
    "expected",
    "acceptance",
    "rank",
    "priority",
    "project",
    "milestone",
    "foundVersion",
    "fixedVersion",
    "due",
    "assignee",
    "reviewer"
  ],
  "maxLength": {
    "title": 200,
    "body": 20000,
    "steps": 5000,
    "actual": 5000,
    "expected": 5000,
    "acceptance": 5000,
    "project": 100,
    "milestone": 100,
    "foundVersion": 100,
    "fixedVersion": 100
  },
  "noteMax": 5000,
  "commentMax": 5000,
  "mentionsMax": 20,
  "linksMax": 20,
  "displayNameMax": 60,
  "queryMax": 200,
  "fileMaxBytes": 8388608,
  "fileTypes": [
    "image/png",
    "image/jpeg",
    "image/gif",
    "image/webp",
    "video/mp4",
    "video/webm"
  ],
  "attendances": [
    "present",
    "no_meeting",
    "leave"
  ],
  "healths": [
    "normal",
    "risk",
    "blocked"
  ],
  "dailyTextMax": 2000,
  "dailyTicketsMax": 20
} as const
