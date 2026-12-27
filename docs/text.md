# Text from a server

Everything here that somebody on the server can write is a place where a password can stand by mistake. This is what is done with each. What stands under "as it is" goes through one function that shows control characters, invisible ones and markup as text and cuts off after 300 characters, and not through a search for passwords.

Never sent by the server:

| Text | Instead |
|---|---|
| Descriptions of units, which hold the whole command when `systemd-run` made the unit | Nothing |
| The field for the full name of an account | Nothing |
| Hashes of passwords | Whether there is one, and whether it is locked |
| Private keys that stand in the file of a certificate | Nothing. Only the first certificate is taken out of the file |
| Variables, labels, arguments and mounts of containers. For Podman the script opens only the list of a storage, which has the name and the image but no arguments | Nothing |

Sent over the connection, and not shown or stored:

| Text | What the report has |
|---|---|
| Commands in crontabs, with their variables | The first program, read as a shell does, or "a command" when that is not certain. A keyed hash of the whole command |
| What stands in front of a key in `authorized_keys` | That there is something, and a keyed hash |
| The comment of a key | Its first word, such as `ops@laptop`, when it has only letters, digits and `_ . @ + : -` |
| The rules for sudo | What they come to for each user, and a keyed hash. A word that is not understood is named when it is a plain one, such as `GONE` |
| Settings of the SSH server | Whether a password or a key gets in, the setting for root, the names on the lists of who may log in, and the words behind `Match` when they ask for more than the user |
| The value of a setting for a certificate that is no plain path | The value when it consists of the characters of a path and `$ % : * @ +`. Without them `a certificate in the settings`, and of an address such as `data:` only the part before the colon |
| Addresses of sources of packages, and the names of files and repositories that apt and dnf make of them | The server, and for apt the suite, such as `deb.debian.org trixie`. A repository that `dnf config-manager` named after its address is shown by the server, or as `a repository` when that is not known. A path can hold a token. An address that is written in no usual way is not shown at all |
| Options of `sshd` on its command line | The name of the option |
| The log of the health checks of a Podman container, with the output of the checks | The state in it, one word such as `unhealthy` |

Shown as it is:

| Text | Who can write it |
|---|---|
| Names of units, also those that `systemd-run --unit` got, and what stands behind the `@` of an instance | root, and for timers and failed services nobody else |
| Names of scripts in folders such as `/etc/cron.daily`, and paths of settings, crontabs and certificates | root |
| Names and images of containers. An image is named with the registry and the path in it, where no program puts a password | Whoever may start one |
| Names, shells and groups of accounts | root |
| Names of the programs that hold a port | Whoever starts one |
| Names and issuers in certificates | Whoever made the certificate |
| Names of sites in the settings of nginx, Apache and Caddy. They are asked for on the ports of the server, and only shown when that gives no answer | Whoever writes the settings |
| Names and versions of packages, of the kernel and of the release | root and the makers of the packages |
| Mount points, devices and kinds of file systems | Whoever may mount |
| The last line of what `ssh` or the login says when no answer comes. It can name the address of the server | The server |

A keyed hash is made with a secret on your machine. Whoever has that secret and the stored answers can try short passwords against it, so the folder with both is readable by you only.
