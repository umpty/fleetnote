# Contributing

This project follows the [umpty handbook](https://github.com/umpty/handbook). Read `process.md` there before the first change.

```sh
make check
```

runs the lint, tests and audit of CI. `make fmt` formats. A change is ready when `make check` passes.

## Requirements

- [Go](https://go.dev/dl/); the toolchain is pinned in `.go-version` and `make` fetches it
- make and `jq`
- A C compiler, which the race detector needs on Linux
- `make setup` installs the remaining tools into `.tools`

## The lab

The lab compares every fact with what the tools of a real system say, and runs in the workflow `lab`. It needs Docker, or KVM for whole machines:

```sh
LAB_IMAGE=debian:13 go test -tags lab -count 1 -v -run TestServer ./lab
LAB_IMAGE=debian:13 go test -tags lab -count 1 -v -timeout 40m -run TestAccess ./lab
LAB_DISK=debian-13-genericcloud-amd64.qcow2 go test -tags lab -count 1 -v -run TestRestart ./lab
```

`TestServer` builds a server from an image, `lab/setup.sh` puts something of every kind on it, and it is read as root and as an ordinary user. After that it takes things away: mirrors, repositories, the way to systemd, the answer of a port. `TestAccess` writes 45 pairs of rules for sudo and settings for sshd by chance, and compares who gets in and who becomes root with real runs of sudo and real logins. `LAB_SEED=7` gives other ones. `TestHolders` gives ports to every program that starts a service at a connection. `TestEngines` has Docker stopped and Podman in its place. `TestRestart` starts an old image of a disk, reads it before and after its updates and a restart, runs containers on it, and asks `needrestart` and `needs-restarting` as well. A change of `internal/probe`, `internal/remote` or `lab` is not done before all are green. The lab takes many workers, so it starts each week and by hand, once, when a pull request is ready:

```sh
gh workflow run lab.yml --ref <branch>
```

Around each of these runs `leavesNothing` compares every file with its times, every process and every service. What may differ is in the list `allowed` in `lab/leaves_test.go`, each with its reason. A login may be on that list, a question of the script may not.

`LAB_FLEETNOTE=/path/to/fleetnote` runs the lab with another version, to see that a new test fails on the old one.

Everything that reads an answer is fuzzed together:

```sh
go test -run '^$' -fuzz FuzzReport -fuzzminimizetime 10x -fuzztime 5m ./internal/fleet
```

`SAMPLE=/tmp/sample.html go test ./internal/page` writes a page with hostile and very long content to look at.

## The ends of support

`make dates` writes `internal/support/dates.tsv` again from [endoflife.date](https://endoflife.date). Do that before a release, and read the difference.

## Deviations

- There is no Windows build, for the reason in [docs/brief.md](docs/brief.md#deviations).
- The tests start a stand-in for `ssh` that is a shell script. It shows how the program deals with a server that misbehaves, and proves nothing about real servers.
