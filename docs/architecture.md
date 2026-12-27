# Architecture

## Context

fleetnote starts the `ssh` program of the user once for each server, sends a shell script to it and reads the answer. It reads a list of servers, and writes to the terminal and to files of the user. It opens no connection itself.

## Components

| Component | Responsible for | May depend on |
|---|---|---|
| `cmd/fleetnote` | Options, files, signals, exit codes | everything below |
| `internal/fleet` | Reading many servers at once, telling why one failed, comparing with the last time | `hosts`, `remote`, `probe`, `judge`, `change`, `store` |
| `internal/hosts` | The list of servers | |
| `internal/remote` | Running `ssh`, with limits | |
| `internal/probe` | The script, and turning its answer into facts | `server`, `safe`, `support` |
| `internal/support` | The end of support of each release | `server` |
| `internal/judge` | Findings: what is wrong, and what will be | `server`, `words` |
| `internal/change` | What is different between two answers of a server | `server`, `words` |
| `internal/store` | The last answers, and writing private files in one step | `server` |
| `internal/report` | The report as text and JSON | `server`, `words` |
| `internal/page` | The report as one HTML page | `report`, `server`, `words` |
| `internal/server` | The facts about a server, as types | |
| `internal/safe` | Making text of others fit to be shown | |
| `internal/words` | Amounts, ages and sizes in words | |

The script only collects. Everything that needs thought happens here, in Go, where it is tested.

## Concurrency

One goroutine for each server, at most `--parallel` of them at work. Each owns its `ssh` process and its result. It reads the answer, judges it, compares it and writes it in every form once, within a time of its own. When that takes too long or brings out a mistake of the program, the report says so about this server and goes on. The main goroutine waits for all. A signal cancels the context, and every `ssh` is ended with all processes that it started.

## Data

**The answer of a server.** The script starts with `mark=`, a random word that is new for every connection. The answer consists of lines that start with this mark: `=` begins a section, `>` a part of it, and `.` ends a part with the exit code of what wrote it and the most bytes that it may have. A section counts only when another one follows it, and a part only when it has an end, a good code and room left. So neither a broken connection, nor a program that failed in front of a pipe, nor a list that was cut off looks whole.

**The last answers** are in `$XDG_STATE_HOME/fleetnote/answers`, one JSON file for each server, readable by the owner only. The name of a file is a hash of the name of the server and the path of the configuration of ssh. Each file holds the version of its format, now 2. One that is damaged or of another version is reported and replaced. Beside them lies `secret`, 32 random bytes. The arguments of jobs, the options of keys and the rules for sudo are kept as HMAC-SHA256 with this secret, because they can hold a password. The first run makes it under a lock on the folder, so that runs at the same time share one. Somebody who has the whole folder has the secret and the hashes, and can try short passwords. Only complete answers are kept, so that a broken connection hides no change.

**The JSON of a report** is described in [json.md](json.md).

**The table of ends of support** is `internal/support/dates.tsv`, made by `make dates` from [endoflife.date](https://endoflife.date), which is published under the MIT license.

## Flows

1. The list of servers is read, and each name is checked: it can be no option for ssh.
2. `ssh -- NAME "sh -s"` gets the script on standard input. The shell reads the whole script before it runs the first command.
3. The answer is cut at the marks, and each section is turned into typed facts. Text goes through `safe.Line` at this point, so nothing behind it holds a control character.
4. The findings are added. The last answer is loaded, and what changed since then is added when the same user read the server both times.
5. The report is written, and after that the new answers replace the old ones. A report that could not be written loses no change.

## Threats

| Asset | Entry point | Trust boundary | Threat | Defence |
|---|---|---|---|---|
| The machine and the terminal of the user | The answer of a server and the messages of ssh | Server to user | Escape codes, reversed or invisible text, HTML | Every text is cleaned where it is read. Control characters, invisible ones and those that turn the direction are shown as their code. The page is made by a template that escapes, holds no script, and has a policy that forbids scripts and connections |
| The report | Files on this machine | Other users of this machine | Reading what is known about the servers | The page and the last answers can be read by their owner only, also when an older file was open to others |
| The other servers in the report | A server that is slow or never stops | Server to user | One server holds up the run or fills the memory | A time limit for each server and for the work on its answer, 16 MiB of answer, 20,000 rows of a list, and 64 KiB of messages. The largest answer of each kind is read, compared and written in under 5 seconds on a worker of GitHub. ssh is ended with everything it started |
| The facts | Files of users on the server, such as a crontab | User of the server to its report | Text that looks like another section | The mark is random for every connection |
| Other servers | The name in the list | List to ssh | A name that is an option of ssh | Names that start with `-` or hold spaces or control characters are refused, and `--` stands before the name |
| The keys of the user | The connection | Server to user | A server uses the forwarded agent, or an open port of the configuration | Forwarding of agent, display and ports is turned off for the connection to the server. A jump host gets what the configuration says, as with `ssh` |
| The identity of a server | The host key | Network | Somebody in between | The options about host keys are never set, so ssh refuses as it does for the user. Without a terminal no question can be answered by accident, also not that of a jump host |
| The other servers in the report | The answer of a server | Server to user | An answer that brings out a mistake of the program | Each server is read, compared and written on its own first, and a panic is told as a failure of that server. A fuzzer runs over the whole way for 35 minutes each week |
| The server | The script | User to server | A change of the server | Only commands that read, with their caches and logs turned off. The lab compares every file, process and service of the server before and after, and fails on what is not on a short list with reasons |
| The server | A socket that starts a service when it is touched | User to server | A service that was stopped runs again | Whether a service runs is read from its control group. Docker and the message bus are asked only when their service runs. A port is not asked when a program that starts others holds it: systemd, also that of a user, inetd, xinetd and their kind, or one that leads to a container where such a program runs. Without root the group of the socket in the kernel tells who holds it, and a port that this leaves open is not asked |
| Files that only root may read | A path that a setting names, or a link in the home of a user | User of the server to root | A user makes root read a file of somebody else, or a pipe that never ends | One function opens every file. It follows links by hand, and one that a user made only to files of that user. The storage of Podman that the settings of a user name has to belong to that user. It checks the open file: a regular one, small enough, within five seconds |
| Passwords | The arguments of jobs, the options of keys, and every other text that somebody writes on a server | Server to the report and to what is stored | A password in the report, or a hash that can be tried | [text.md](text.md) lists every text and what is done to it. Hashes are keyed with a secret of this machine, which does not help against somebody who has that too |

Out of scope:

- A server that lies about itself. Its answers are shown as its answers.
- An `ssh` configuration that turns off the check of host keys. It is the choice of the user.
- Other programs of the same user on the machine where the report is made.

## Constraints

Linux and macOS, x86-64 and ARM64, with OpenSSH. Servers with Linux and a POSIX shell.

| Budget | Target | Measured by |
|---|---|---|
| Start, 99th percentile of 100 runs of `--version` | under 50 ms | `TestBudgets` in `lab` |
| A report about 50 servers whose answers are there at once, with the page | under 5 s and 200 MB | `TestBudgets` in `lab` |
| One server on the local network | under 5 s | by hand |

On a worker of GitHub the start takes 2 ms, and 50 servers take 0.2 s and 28 MB. A Debian server in a container, with 225 certificates and 60 names on its port, takes 2.4 s.

## Design tokens

`internal/page/page.css` defines them at the top. The page has no script, no font and no image of its own.
