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

## The ends of support

`make dates` writes `internal/support/dates.tsv` again from [endoflife.date](https://endoflife.date). Do that before a release, and read the difference.

## Deviations

- There is no Windows build, for the reason in [docs/brief.md](docs/brief.md#deviations).
- The tests start a stand-in for `ssh` that is a shell script. It shows how the program deals with a server that misbehaves, and proves nothing about real servers.
