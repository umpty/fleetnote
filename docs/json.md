# JSON

`fleetnote --json` writes one document. Within a major version fields are added, and never renamed or removed.

- `null` means that something was not read, and `unread` says why. An empty list means that there is none.
- Times are in UTC, such as `2026-12-27T12:00:00Z`. Days are `2028-06-30`. Sizes are in bytes.
- Text that came from a server holds no control character and no invisible one. Those are written as their code, such as `<U+001B>`, and a text of more than 300 characters is cut off with `...`.

| Field | Holds |
|---|---|
| `format` | Version of the document, now 1 |
| `version` | Version of fleetnote |
| `made` | When the report was made |
| `support_dates_from` | Day on which the ends of support were collected |
| `servers` | One object for each server, in the order in which they were named |

## A server

| Field | Holds |
|---|---|
| `name` | The name that was given to ssh |
| `reached` | Whether it answered. Without it only `failure`, `advice` and `compared_with` say something |
| `complete` | Whether the answer has an end. Otherwise `failure` says why not |
| `failure`, `advice` | What went wrong, and what to do about it |
| `login` | `user` and whether that is `root` |
| `clock` | `server`: its time. `here`: the time here at that moment. `booted_at`, `boot_id` |
| `system` | `id`, `version` and `name` of the release, `kernel`, `architecture`, `container` when it is one, and `rolling` for a system without releases. `support_ends` is the last day with updates for everybody, `extended_ends` that of the longer support that this server gets. `support` explains, and `support_sold` says that longer support exists for sale |
| `memory` | `total`, `available`, `swap_total`, `swap_available` |
| `disks` | `mount`, `device`, `kind`, `read_only`, `size`, `used`, `available`, `files`, `files_free` |
| `updates` | `manager`, `listed_at`: when the server last refreshed the oldest of its lists of packages, `missing`: the server, for apt the suite, or the name of each list that it should have and has not, so that more can be waiting, `security_known`: whether the system tells which updates are for security, and `waiting` with `name`, `installed`, `available` and `security` |
| `restart` | `needed` and `reasons` |
| `certificates` | `names`, `issuer`, `self_signed`, `starts`, `ends`, `fingerprint`: SHA-256, `in_use`: false when it only lies in the store of certbot, `seen`: files and ports. In the order of `ends` |
| `failed_units` | `name`, `result`, `since` |
| `jobs` | `kind`: `timer`, `cron`, or `script` for one in a folder such as `cron.daily`, `name`: the unit, the first program that the job starts, or the script, `when`, `user`, `last`, `next`, `result`: `ok` or `failed`, `digest` changes with the arguments or the contents |
| `containers` | `engine`, `owner`: the user who runs it, `name`, `image`, `state`, `health`, `image_built`, `started` |
| `ports` | `protocol`, `port`, `addresses`, `open`: whether it listens on more than the server itself, `program`, `user` |
| `users` | Those with a login shell: `name`, `id`, `shell`, `admin`: every way to root that was found, such as `sudo`, `sudo with the password of root`, `sudo to edit every file`, `sudo for some commands` and `group docker`, or the group that the settings of Docker name, `rules` changes with the rules for sudo, `password`: `set`, `locked` or `none`, `expired`, `ssh_password` and `ssh_key`: whether a password and a key let this user in over SSH from an address outside, and `keys` with `kind`, `fingerprint`, `comment`: its first word, `limited`: whether options stand in front of the key, and `digest`, which changes with these |
| `ssh` | `passwords`: whether a password may be used, `root`: the setting for root, `limits`: the settings that let some users in or keep them out. `users` tells what holds for each user |
| `backups` | `name`, `last`, `failed`, `note` |
| `unread` | `what` could not be read, `why`, and the `topic` that it belongs to |
| `findings` | `level`: `fault` is wrong now, `notice` will be or may be. `topic`, `text` |
| `compared_with` | When the last complete answer was read. `null` when there is none |
| `changes` | What is different since then: `topic`, `text` |

`digest` and `rules` are made with a secret that is kept on the machine that makes the report. They can be compared with those of the same machine only. Whoever has the secret too can try short passwords against them. [text.md](text.md) tells what happens to every text of a server.

`text`, `failure`, `advice`, `why`, `note` and `reasons` are for people, and their words can change.

```sh
fleetnote --json | jq -r '.servers[] | select(.restart.needed) | .name'
```
