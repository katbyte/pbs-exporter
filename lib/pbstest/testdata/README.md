# testdata

What the stand-in backup server answers: one file per question, named for its path under `/api2/json` with dots between, and `.ns-` and the namespace after for a question about one namespace. Task logs are in `task-logs.json`, by UPID, which a file name cannot hold.

They were written by hand, in the shape the throwaway server `make testacc` runs answers in. Every name, address and note in them is made up, and every time is reckoned from 2026-12-14 12:00 UTC.

They hold one server with three datastores: one in use, one on a removable disk that is not plugged in, and one in read-only maintenance. Between them are a namespace, a failed verify, a protected snapshot, an encrypted one, jobs of every kind in every state, tasks running, failed, warned and lost track of, and two updates waiting. It has a subscription, a backup and a restore going on, a token that expires after its user does, and two traffic control rules, one of which limits nothing.

Never put a real answer here as it came. It names guests, owners and the people who started each task.
