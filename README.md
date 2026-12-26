<img src=".github/logo.svg" width="72" height="72" alt="">

# fleetnote

One page about all your servers, read over SSH without installing anything on them.

Not released yet.

## Install and update

Linux and macOS:

```sh
curl -fsSL https://raw.githubusercontent.com/umpty/install/main/install.sh | sh -s -- fleetnote
```

Windows:

```powershell
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/umpty/install/main/install.ps1))) -Name fleetnote
```

Run the same command again to update. With Homebrew: `brew install umpty/tap/fleetnote` and `brew upgrade`.

## Usage

```sh
fleetnote
```

## Development

```sh
make check
```

See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE)
