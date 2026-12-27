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
| `updates` | `manager`, `listed_at`: when the server last refreshed its list of packages, `security_known`: whether the system tells which updates are for security, and `waiting` with `name`, `installed`, `available` and `security` |
| `restart` | `needed` and `reasons` |
| `certificates` | `names`, `issuer`, `self_signed`, `starts`, `ends`, `fingerprint`: SHA-256, `in_use`: false when it only lies in the store of certbot, `seen`: files and ports. In the order of `ends` |
| `failed_units` | `name`, `description`, `result`, `since` |
| `jobs` | `kind`: `timer` or `cron`, `name`: the unit, or the programs that the job starts, `when`, `user`, `last`, `next`, `result`: `ok` or `failed` |
| `containers` | `engine`, `name`, `image`, `state`, `health`, `image_built`, `started` |
| `ports` | `protocol`, `port`, `addresses`, `open`: whether it listens on more than the server itself, `program`, `user` |
| `users` | Those with a login shell: `name`, `id`, `shell`, `admin`: what makes them an administrator, `password`: `set`, `locked` or `none`, `expired`, and `keys` with `kind`, `fingerprint` and `comment` |
| `ssh` | `passwords`: whether a password may be used, `root`: the setting for root |
| `backups` | `name`, `last`, `failed`, `note` |
| `unread` | `what` could not be read, and `why` |
| `findings` | `level`: `fault` is wrong now, `notice` will be or may be. `topic`, `text` |
| `compared_with` | When the last complete answer was read. `null` when there is none |
| `changes` | What is different since then: `topic`, `text` |

`text`, `failure`, `advice`, `why`, `note` and `reasons` are for people, and their words can change.

```sh
fleetnote --json | jq -r '.servers[] | select(.restart.needed) | .name'
```
