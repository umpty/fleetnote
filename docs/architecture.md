# Architecture

## Context

fleetnote starts the `ssh` program of the user once for each server, sends a shell script to it and reads the answer. It reads a list of servers, and writes to the terminal and to files of the user. It opens no connection itself.

## Components

| Component | Responsible for | May depend on |
|---|---|---|
| `cmd/fleetnote` | Options, files, signals, exit codes | everything below |
| `internal/fleet` | Reading many servers at once, and telling why one failed | `hosts`, `remote`, `probe`, `judge` |
| `internal/hosts` | The list of servers | |
| `internal/remote` | Running `ssh`, with limits | |
| `internal/probe` | The script, and turning its answer into facts | `server`, `safe`, `support` |
| `internal/support` | The end of support of each release | `server` |
| `internal/judge` | Findings: what is wrong, and what will be | `server`, `words` |
| `internal/report` | The report as text and JSON | `server`, `words` |
| `internal/server` | The facts about a server, as types | |
| `internal/safe` | Making text of others fit to be shown | |
| `internal/words` | Amounts, ages and sizes in words | |

The script only collects. Everything that needs thought happens here, in Go, where it is tested.

## Concurrency

One goroutine for each server, at most `--parallel` of them at work. Each owns its `ssh` process and its result. The main goroutine waits for all. A signal cancels the context, and every `ssh` is ended with all processes that it started.

## Data

**The answer of a server.** The script starts with `mark=`, a random word that is new for every connection. The answer consists of lines that start with this mark: `=` begins a section, `>` a part of it, and `!` names something that could not be read. A section counts only when another one follows it, so a broken connection never leaves half a list that looks whole.

**The table of ends of support** is `internal/support/dates.tsv`, made by `make dates` from [endoflife.date](https://endoflife.date), which is published under the MIT license.

## Flows

1. The list of servers is read, and each name is checked: it can be no option for ssh.
2. `ssh -- NAME "sh -s"` gets the script on standard input. The shell reads the whole script before it runs the first command.
3. The answer is cut at the marks, and each section is turned into typed facts. Text goes through `safe.Line` at this point, so nothing behind it holds a control character.
4. The findings are added, and the report is written.

## Threats

| Asset | Entry point | Trust boundary | Threat | Defence |
|---|---|---|---|---|
| The machine and the terminal of the user | The answer of a server and the messages of ssh | Server to user | Escape codes, reversed or invisible text, HTML | Every text is cleaned where it is read. Control characters, invisible ones and those that turn the direction are shown as their code. Nothing in an answer is ever run |
| The other servers in the report | A server that is slow or never stops | Server to user | One server holds up the run or fills the memory | A time limit for each server, 16 MiB of answer, and 64 KiB of messages. ssh is ended with everything it started |
| The facts | Files of users on the server, such as a crontab | User of the server to its report | Text that looks like another section | The mark is random for every connection |
| Other servers | The name in the list | List to ssh | A name that is an option of ssh | Names that start with `-` or hold spaces or control characters are refused, and `--` stands before the name |
| The keys of the user | The connection | Server to user | A server uses the forwarded agent, or an open port of the configuration | Forwarding of agent, display and ports is turned off for every connection |
| The identity of a server | The host key | Network | Somebody in between | The options about host keys are never set, so ssh refuses as it does for the user. Without a terminal no question can be answered by accident, also not that of a jump host |
| The server | The script | User to server | A change of the server | Only commands that read, with their caches and logs turned off. The lab compares the files of the server before and after |

Out of scope:

- A server that lies about itself. Its answers are shown as its answers.
- An `ssh` configuration that turns off the check of host keys. It is the choice of the user.
- Other programs of the same user on the machine where the report is made.

## Constraints

Linux and macOS, x86-64 and ARM64, with OpenSSH. Servers with Linux and a POSIX shell.

| Budget | Target | Measured by |
|---|---|---|
| Start, `--version` | under 50 ms | by hand, 100 runs |
| One server on the local network | under 5 s, of which under 0.1 s here | the lab |
| Memory for 50 servers | under 200 MB | the lab |
