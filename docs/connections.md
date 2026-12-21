# Connecting to a server

[日本語](connections-ja.md) · [Documentation](README.md)

This page covers credentials, every protocol but SFTP, and the limits on a connection. [SFTP](sftp.md) has a page of its own. `goft test` shows which settings a connection ends up with and where each came from.

## Credentials

goft takes `user` and `password` from the first of these that has them:

1. the configuration file
2. on Windows, the Credential Manager
3. `~/.ssh/config` for `sftp` (user only), `~/.netrc` for `ftp` and `ftps`

SFTP signs in with keys as well, and falls back to the name of the account goft runs as. FTP has no such fallback, and goft never signs in anonymously.

### Environment variables

`${NAME}` works in any value, so a password need not be in the file:

```yaml
      user: uploader
      password: ${INVOICE_PASSWORD}
```

goft refuses to start when the variable is not set.

### netrc

`ftp` and `ftps` read `~/.netrc`, or `%USERPROFILE%\.netrc` on Windows. `netrc_file` names another file, and so does the `NETRC` environment variable.

```
machine invoice-ftp
login uploader
password secret
```

When the job sets `user`, only an entry with that `login`, or with none, is used. A `default` entry applies to hosts that have no entry of their own. On Linux and macOS goft warns when other users can read the file; `chmod 600 ~/.netrc` fixes that.

### Windows Credential Manager

Register an entry for each server, named `goft:<protocol>://<host>`, under the account that runs goft:

```
cmdkey /generic:goft:ftp://invoice-ftp /user:uploader /pass:secret
cmdkey /generic:goft:smb://fileserver /user:svc-transfer /pass:secret
```

`<host>` is the job's `host`, exactly as written. `credential_target` reads an entry with another name. The entries Windows itself keeps for network shares, through Explorer or `net use`, are reserved for Windows, so goft cannot use them.

## FTP

```yaml
    remote:
      protocol: ftp
      host: invoice-ftp
      path: /upload/invoice
```

FTP sends the password and the files in the clear. Use `ftps` or `sftp` where the server offers them.

Data connections are passive: the server names a port and goft connects to it.

## FTPS

`ftps` is FTP with the login, the listings and the files encrypted by TLS 1.2 or later. It is not SFTP, which SSH servers speak.

```yaml
    remote:
      protocol: ftps
      host: ftp.example.com
      path: /upload/invoice
```

**Explicit or implicit.** goft connects to port 21 and asks for TLS with `AUTH TLS`, which most servers expect. For a server that speaks TLS from the first byte, on port 990, set `implicit_tls: true`.

**The certificate is always verified.** It has to be valid for the name in `host` and signed by a CA the system trusts. If your company has a CA of its own, or the server signs its own certificate, name the certificate to trust in a PEM file:

```yaml
      ca_file: /etc/goft/company-ca.pem
```

This file replaces the system's CAs for the job. A server that cannot be verified, or that refuses TLS, is not sent the password, and there is no setting to change that.

To see what certificate a server presents, and the fingerprint of a file:

```bash
openssl s_client -connect ftp.example.com:21 -starttls ftp -showcerts </dev/null
```

```bash
openssl x509 -in company-ca.pem -noout -fingerprint -sha256
```

Compare the fingerprint with the one the server's administrator gives you before you trust the file.

**TLS session reuse.** Servers such as vsftpd, FileZilla Server and ProFTPD require each data connection to resume the TLS session of the login. goft does, by session tickets. A server that resumes TLS 1.2 sessions only by session ID does not get along with that; see [Troubleshooting](troubleshooting.md#ftp-and-ftps).

**Firewalls.** A firewall cannot read an encrypted control connection to find out which port to open. The server's range of passive ports has to be open.

## SMB

```yaml
    remote:
      protocol: smb
      host: fileserver
      share: shared
      path: invoice/in          # below the share
      user: svc-transfer
      password: ${SMB_PASSWORD}
      domain: EXAMPLE           # if the account needs one
```

goft connects to the share itself; it does not have to be mounted. It signs in with NTLM; Kerberos is not supported.

## Another local directory

```yaml
    remote:
      protocol: local
      path: /backup/invoice
```

With `protocol: local` the remote side is a second directory on this machine, or a network share mounted there. Everything else works as for a server: temporary names, verification, retries and the log. The two directories must be separate; goft refuses one inside the other. `goft test` has no connection to open here, so it checks the second directory instead:

```console
config        /etc/goft/goft.yaml     OK

job           invoice-archive         send
local         /data/out/invoice       OK  readable and writable
resolve       path = /backup/invoice  (yaml)
remote        /backup/invoice         OK
send (write)  writable                OK
```

## Paths on the server

`remote.path` uses `/` whatever the server runs. Over sftp and ftp, a path without a leading `/` starts from the directory the login lands in. `~` is not expanded.

A `send` job creates `remote.path` if it does not exist. A `recv` job needs it to be there.

## Upper and lower case

goft needs to know whether the remote side treats `A.csv` and `a.csv` as one name, to recognise a file that is already there and to avoid writing two files onto one.

| Remote side | goft assumes |
|---|---|
| `smb` | One name |
| `sftp`, `ftp`, `ftps` | Two names |
| `local` | One name on Windows and macOS, two elsewhere |

Set `case_insensitive` where that is wrong, for example to `true` for OpenSSH on Windows.

## Timeouts

- `connect_timeout` (30 seconds) covers everything up to a usable connection: ssh-agent, TCP, TLS or SSH, and signing in.
- `io_timeout` (5 minutes) is how long a connection may move no data while goft waits for it. The connection is then dropped and the file tried again over a new one. It does not limit how long a transfer may take: a large file that keeps moving is never cut off.

## Limiting the bandwidth

`bandwidth_limit_mibs` limits the file data a job moves per second, in MiB/s, over all of its workers together. `0.5` works too.

What is read back for verification counts as well, so with `verify: hash` a file effectively travels at about half the limit. Directory listings do not count.
