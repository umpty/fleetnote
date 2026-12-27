<img src=".github/logo.svg" width="72" height="72" alt="">

# fleetnote

One page about all your servers, read over SSH without installing anything on them.

Not released yet.

## Install and update

```sh
curl -fsSL https://raw.githubusercontent.com/umpty/install/main/install.sh | sh -s -- fleetnote
```

Run the same command again to update. With Homebrew: `brew install umpty/tap/fleetnote` and `brew upgrade`. It runs on Linux and macOS.

## Usage

```sh
fleetnote web1 db1
```

```
web1  Debian GNU/Linux 13.8 (trixie), aarch64, up 43 days, as ops, without root
  support       until 2030-06-30, by the LTS team from 2028-08-09
  disk          / 50% of 205 GiB
  memory        4.1 GiB of 7.7 GiB left, swap 822 MiB of 1024 MiB left

db1  Alpine Linux v3.20, x86_64, up 213 days, as root
  fault         support ended on 2026-04-01
  fault         /var is 97% full
  support       until 2026-04-01
  disk          / 41% of 20 GiB, /var 97% of 40 GiB
  memory        1.2 GiB of 4.0 GiB left

2 servers, 1 with a fault
```

A server is a name that `ssh` knows. Your configuration, agent, jump hosts and known host keys are used as they are.

`fleetnote --help` describes every option, and `fleetnote --show-script` prints exactly what a server is asked to run.

## Configuration

Write your servers in `~/.config/fleetnote/hosts`, or on macOS in `~/Library/Application Support/fleetnote/hosts`, one on each line. Then `fleetnote` reads them all.

## Development

```sh
make check
```

See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE). The ends of support come from [endoflife.date](https://endoflife.date).
