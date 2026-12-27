# Development

```bash
make            # format and build
make test       # the tests, under the race detector
make test-live  # the live tests, against a server you name
make testacc    # the live tests, against a throwaway server in Docker
make check-all  # build, tests, every linter and the dependency check
```

Dependencies are vendored. The dev tools are pinned in `.tools/go.mod` and the makefile, and `make tools` installs them into `.tools/bin`.

## How it is put together

- [`lib/server`](../lib/server) is the only part that knows the API: which reads answer each question, and how to put their answers together. It asks through [pbs-mcp](https://github.com/katbyte/pbs-mcp)'s client, which is made from the server's own description of its API and tested against a real server.
- [`lib/poll`](../lib/poll) asks about each part of the server on that part's own schedule and keeps the last good answer to each question.
- [`lib/readings`](../lib/readings) turns what the poller knows into the page.

## The tests

`make test` needs no server.

- **The page.** It is built from a server the test makes up and kept whole in [`lib/readings/testdata/page.txt`](../lib/readings/testdata/page.txt). A renamed reading shows up as a difference there. `go test ./lib/readings -update` rewrites the file once the change is meant.
- **The server's answers.** [`lib/pbstest`](../lib/pbstest) is a stand-in server that answers over https from saved answers in its `testdata`, with every name made up. They are written by hand, in the shape a real server answers in.
- **Read only.** The stand-in refuses anything but a read, and the tests check every question asked was one.
- **The whole program.** The command tests run it against the stand-in, certificate fingerprint and all.

## The live tests

`make test-live` runs the program against a real server and holds the page to what that server says when asked directly: its version, every datastore, how many snapshots each keeps, and how many jobs of each kind it has.

It only reads and knows nothing of the server beforehand, so any Proxmox Backup Server will do. Use the token the program is meant to run with:

```bash
export PBS_EXPORTER_TEST_SERVER=pbs.example.net
export PBS_EXPORTER_TEST_TOKEN_ID='metrics@pbs!exporter'
export PBS_EXPORTER_TEST_TOKEN_SECRET=xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx
export PBS_EXPORTER_TEST_FINGERPRINT=AB:CD:...
make test-live
```

A `.testenv.sh` holding those lines is ignored by git.

## A throwaway server

`make testacc` needs no server of yours, only Docker. It:

1. builds a Proxmox Backup Server from Proxmox's own packages ([`testpbs`](../testpbs))
2. fills it with made-up backups, jobs and tasks: a failed verify, an encrypted backup, a backup cut off partway, one left unfinished, a sync from a server that is not there, a datastore offline and one read-only
3. makes the token the README says to make, with the same grants
4. runs the live tests against it, and removes it

On that server one more test runs. It looks for each of those things on the page by name, so a reading is not passed for being empty on both sides.

Proxmox builds the server for x86-64 only. On an Arm Mac Docker runs it under emulation. Once the image is built, a run takes about a minute. The `acceptance` workflow runs it on every push.
