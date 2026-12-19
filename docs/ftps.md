# Transferring over FTPS

`protocol: ftps` is FTP with the login and every file encrypted by TLS. Use it
for a server that offers FTP over TLS — "FTPS", "FTP over SSL", "FTPES" — rather
than plain FTP. SFTP is a different protocol altogether, spoken by SSH servers;
for that, use `protocol: sftp`.

```yaml
jobs:
  - name: invoice-upload
    direction: send
    local:
      path: /data/out/invoice
    remote:
      protocol: ftps
      host: ftp.example.com
      user: uploader
      password: ${GOFT_FTP_PASSWORD}
      path: /upload/invoice
```

Everything else about the job is as it is for `ftp`: the same scan, the same
verification, the same log, and the same credentials. `user` and `password`
come from the job, from `~/.netrc` (`%USERPROFILE%\.netrc` on Windows), or on
Windows from a Credential Manager entry named after the protocol:

```
cmdkey /generic:goft:ftps://ftp.example.com /user:uploader /pass:secret
```

## Explicit and implicit TLS

FTP servers offer TLS in one of two ways, and the server's documentation or
its administrator says which.

- **Explicit TLS** is the usual one, and what `protocol: ftps` does. goft
  connects to port 21 as for plain FTP, asks for TLS with `AUTH TLS`, and only
  then logs in.
- **Implicit TLS** is the older way: the server speaks TLS from the first byte,
  on port 990. Set `implicit_tls: true` for a server that only does this.

```yaml
    remote:
      protocol: ftps
      host: ftp.example.com
      implicit_tls: true          # TLS from the first byte, on port 990
      path: /upload/invoice
```

`port` overrides either default, as it does for every protocol.

Either way, the data connections that carry the files and the listings are
encrypted as well: goft always asks for that (`PROT P`), and does not offer to
leave them in the clear.

A server that will not speak TLS is never logged in to. If it refuses `AUTH
TLS`, or does not answer in TLS on the implicit port, the connection fails
before the user name and password are sent: an ftps job does not fall back to
plain FTP.

## Certificate verification

The server proves who it is with its certificate. goft accepts it only if

- it carries the name in `host` — a host name, or the IP address when `host`
  is one — and
- it was signed by a certificate authority this machine trusts: the system's
  certificate store, as for a web browser — the Windows certificate store, the
  macOS keychain, or the CA bundle of the Linux distribution.

A server whose certificate came from a public CA needs nothing more. Many FTPS
servers inside a company have a certificate from the company's own CA instead,
or one that signed itself. For those, `ca_file` names a PEM file of the
certificates to trust:

```yaml
    remote:
      protocol: ftps
      host: ftp.example.com
      ca_file: /etc/goft/company-ca.pem
      path: /upload/invoice
```

- The file holds one certificate or several, each between `-----BEGIN
  CERTIFICATE-----` and `-----END CERTIFICATE-----`.
- It is trusted **in place of** the system's store, not as well as it: the job
  trusts exactly the CAs in the file and no others.
- For a certificate that signed itself, put the server's certificate itself in
  the file. It is trusted for the name it carries, and only that name.
- A relative path is resolved against the directory of the configuration file
  it is written in, as for every other file goft reads.

Ask the server's administrator for the CA certificate. Lacking that, `openssl`
shows what the server presents. The last of the certificates it prints is the
one to put in `ca_file`: a CA's, or the server's own when that signed itself.

```bash
openssl s_client -connect ftp.example.com:21 -starttls ftp -showcerts </dev/null   # explicit TLS
openssl s_client -connect ftp.example.com:990 -showcerts </dev/null                # implicit TLS
```

What this prints came over the network, from whatever answered. Check its
fingerprint with the server's administrator before trusting it:

```bash
openssl x509 -in company-ca.pem -noout -fingerprint -sha256
```

There is no setting to skip verification. A certificate that cannot be
verified means the job cannot tell the server from anything else that answers
on its address, and goft does not send it the password.

## What goft test shows

`goft test` lists how the connection is encrypted alongside the rest of what
it resolved, and then connects. This was captured from a run of a job with
`implicit_tls` and `ca_file` against goft's own test server, with the paths,
the host, the port and the user name rewritten:

```console
config        /etc/goft/goft.yaml                        OK

job           invoice-upload                             send
local         /data/out/invoice                          OK  readable and writable
resolve       host = ftp.example.com                     (yaml)
resolve       port = 990                                 (yaml)
resolve       implicit_tls = true                        (yaml)
resolve       ca_file = /etc/goft/company-ca.pem         (yaml)
resolve       user = uploader                            (yaml)
resolve       password = REDACTED                        (yaml)
connect       ftps://ftp.example.com:990/upload/invoice  OK
send (write)  writable                                   OK
```

When the certificate is from a CA the job does not trust, the connection fails
and the error says what to do about it, captured and rewritten the same way:

```console
config   /etc/goft/goft.yaml     OK

job      invoice-upload          send
local    /data/out/invoice       OK  readable and writable
resolve  host = ftp.example.com  (yaml)
resolve  port = 21               (yaml)
resolve  implicit_tls = false    (default)
resolve  user = uploader         (yaml)
resolve  password = REDACTED     (yaml)
connect  ftps                    FAILED  ftp login as uploader on ftp.example.com:21: tls: failed to verify certificate: x509: certificate signed by unknown authority: if a private CA signed the server's certificate, set remote.ca_file to that CA's certificate
```

With explicit TLS the handshake happens as goft logs in, which is why the
message starts with the login. A certificate for another name reads
`x509: certificate is valid for …, not …`; an expired one says so.

## Things that differ from plain FTP

**TLS session reuse.** Each data connection resumes the TLS session of the
control connection. vsftpd, FileZilla Server and ProFTPD insist on that by
default, so that nobody but the client that logged in can open a data
connection. goft resumes with a TLS session ticket, which is the only way Go
resumes a session. A server that resumes TLS 1.2 sessions only by session ID
and insists on reuse refuses every transfer — vsftpd says `522 SSL connection
failed: session reuse required`. Turning on TLS 1.3 or session tickets on the
server gets past it.

**Firewalls.** A firewall that opens FTP's data ports by reading the control
connection — an FTP ALG, or "FTP inspection" — cannot read it once it is
encrypted. The server's range of passive ports has to be open to goft instead.

**TLS 1.2 or later.** goft does not negotiate anything older.
