# Brief

| Field | Value |
|---|---|
| Size | application |
| Blueprint | [cli.md](https://github.com/umpty/handbook/blob/main/blueprints/cli.md) and [security-tool.md](https://github.com/umpty/handbook/blob/main/blueprints/security-tool.md) |
| Stack | go |
| Owner | ssl |

## Problem

Whoever looks after five to fifty servers has no page that says how they are. Which one runs a system without support, which waits for a restart, where does a certificate end next week, which job has failed for a month, who can log in. The answers are on the servers, one login and ten commands each. Tools that collect them want an agent on every server, a service with a database, or Python and a playbook, and that is too much for a small number of servers. So nobody looks until something breaks.

## Users

People who keep a handful to some dozens of Linux servers and log in to them with ssh: developers with servers of their own, small teams, administrators who take over servers from somebody else. They have an SSH configuration and a key that works. Often they are not root.

## Prior art

Used on 2026-12-27 against containers of Debian 13 and AlmaLinux 9 with an account that is not root.

| Tool | Used or read | Gets right | Gets wrong | We take |
|---|---|---|---|---|
| exosphere 3.0.5 | Used | Closest to this. No agent, reads updates of many servers at once over SSH, reports in text, HTML and JSON | Needs a file that lists every server again, Python 3.13, and rules for sudo to refresh. Knows updates and restarts only. Said 0 updates for a server that had no package lists at all. Connected to a server whose host key was not known, where `ssh` refused. Left a copy of the package cache on the server | Several formats, one row for each server |
| Ansible 2.22, `setup` | Used | Many facts of hardware and system, any inventory | Failed on Debian, because there is no Python on the server. Its facts have no updates, no end of support, no certificates, jobs, ports or users. They hold the environment of the login, in a file that everybody may read | |
| ansible-cmdb 1.31 | Used | One static HTML page made of the facts of Ansible | Does not start on Python 3.13. Shows what Ansible knows and nothing else | One page in one file |
| osquery | Read, its manual | Nearly every fact, as tables | A program and a service on every server, and a fleet manager to see more than one | |
| Cockpit | Read, its manual | Good pages about one server | One server at a time, and it needs its bridge or Python there. Runs code of the server in the browser of the user | |
| Checkmate | Read, its manual | Watches all the time and warns | A service with MongoDB, and an agent on every server for memory and disks | |

## What makes this one worth using

1. The first report takes one command: `fleetnote web1 db1`. It uses the ssh program and the configuration that already work, and needs nothing on the server but a shell.
2. It covers what a person wants to know about a server, in one page, and says what changed since the last time.
3. It is honest. What could not be read without root is named, and a server without package lists has updates that are not known, not none.
4. It is safe to point at any server. It writes nothing there, the check of host keys stays as it is, and nothing that a server answers can run or hide something in the terminal or the page.

## Stack

Go: a network tool that ships as one binary to people without a toolchain, and spends its time waiting for many connections ([stack.md](https://github.com/umpty/handbook/blob/main/stack.md), step 3). Rust fits as well and would gain nothing here. Python was ruled out because of the installation.

## Scope

- For each server: system, version and end of support, waiting updates, whether a restart is needed, certificates and their end, failed and scheduled jobs, disks and memory, containers with the age of their image, open ports, users who may log in, age of the last backup where it can be seen.
- Debian, Ubuntu, the Red Hat family, Alpine and Arch in full. Every other Linux without its updates, which the report says.
- One command that writes the report in the terminal, as JSON or as one HTML page.
- What changed since the last time.

## Non goals

- Changing a server, installing updates, running commands on many servers.
- Watching all the time, sending messages, a service, a database.
- Asking for a password, using sudo.
- Finding servers. Only what is named is read.
- Systems other than Linux.
- Known holes in packages, and advice about security.

## Updates

One command installs and updates it on Linux and macOS, with the umpty installer or Homebrew. The last answer of each server is stored with the version of its format. A version that does not know a stored format says so and starts again.

## Budgets

In [architecture.md](architecture.md#constraints).

## Entry points

In [architecture.md](architecture.md#threats).

## Deviations

- **No Windows build.** A report is private because its file is readable by its owner only, and ssh is stopped together with the programs that it started. Both work differently on Windows, and neither was tested there.
- **No finding files, SARIF or audit log** from the blueprint of a security tool. This describes servers and does not hunt for holes. `--show-script` prints exactly what runs on a server.
- **The exit code does not depend on how the servers are.** It says whether they were read. The report is a list and not a check.

## Done

- `fleetnote web1` gives a complete report on Debian 11 to 13, Ubuntu 22.04 to 26.04, AlmaLinux 8 to 10, Fedora, Alpine and Arch, with and without root, and every fact is equal to what the system itself says. The lab shows it.
- A run changes no file on any of these servers, starts no service and leaves no process.
- A server that never answers, answers without end or answers with escape codes, HTML and false marks neither stops the others nor changes the terminal or runs in the page.
- An unknown or changed host key ends in a refusal, also that of a jump host.
- A report about 20 servers takes no longer than the slowest one of each 16.
- Every option, exit code and JSON field is documented and tested.
