# SFTP

[日本語](sftp-ja.md) · [Documentation](README.md)

goft reads `~/.ssh/config`, uses `ssh-agent` and checks `known_hosts` much as `ssh` does. If `ssh invoice-sftp` connects without asking anything, this usually works too:

```yaml
    remote:
      protocol: sftp
      host: invoice-sftp        # may be a Host alias
      path: /upload/invoice
```

`goft test` shows what each setting ended up as and where it came from.

## Where settings come from

What the job says wins, then `~/.ssh/config`, then `/etc/ssh/ssh_config`, then the default. `host` is the exception: if the alias has a `HostName`, goft connects to that.

goft uses these directives: `HostName`, `Port`, `User`, `IdentityFile`, `IdentitiesOnly`, `IdentityAgent`, `UserKnownHostsFile` and `StrictHostKeyChecking`.

- `ProxyJump` and `ProxyCommand` are not supported. goft warns and connects directly.
- `Match` is understood only as `Match host` and `Match all`. A default file with any other `Match` is skipped with a warning, and none of its settings apply.
- `ssh_config_file` names one file to read in place of both. If it cannot be read or parsed, the job does not start.
- `use_ssh_config: false` turns all of this off.

## Keys

**A key named in the job** with `private_key` is the only key offered. If it has a passphrase, ssh-agent has to hold it, or `private_key_passphrase` has to be set. Otherwise the job fails.

```yaml
      private_key: ~/.ssh/id_invoice
      private_key_passphrase: ${INVOICE_KEY_PASSPHRASE}
```

**Otherwise** goft uses the `IdentityFile` entries of `~/.ssh/config`, or without any `~/.ssh/id_ed25519` and `~/.ssh/id_rsa`, together with the keys in ssh-agent. A key file that needs a passphrase goft does not have is skipped with a warning.

goft offers keys in this order, and tries `password` last:

1. key files that ssh-agent also holds, signed by the agent
2. the other keys in the agent, unless `IdentitiesOnly yes` is set
3. key files the agent does not hold

Servers give up after a number of keys, often six. If the agent holds many, name the right one with `private_key`.

Only public keys and passwords are supported. A server that insists on keyboard-interactive or Kerberos sign-in cannot be used.

## ssh-agent

With an agent, a key can be used without its passphrase being anywhere in goft's configuration:

```console
config        /etc/goft/goft.yaml                                       OK

job           invoice-upload                                            send
local         /data/out/invoice                                         OK  readable and writable
resolve       host = invoice-sftp                                       (yaml)
resolve       port = 22                                                 (yaml)
resolve       user = uploader                                           (yaml)
resolve       ssh_agent = /run/user/1000/ssh-agent.sock (holds 2 keys)  (env)
resolve       known_hosts = /home/svc-transfer/.ssh/known_hosts         (yaml)
connect       sftp://invoice-sftp:22/upload/invoice                     OK
send (write)  writable                                                  OK
```

goft looks for the agent here, and the first that is set decides:

1. `use_ssh_agent: false`: no agent
2. `ssh_agent` in the job: a socket, or a named pipe on Windows
3. `IdentityAgent` in `~/.ssh/config`: a path, `SSH_AUTH_SOCK`, `$NAME` or `none`
4. the `SSH_AUTH_SOCK` environment variable
5. on Windows, the OpenSSH Authentication Agent service (`\\.\pipe\openssh-ssh-agent`)

With `private_key` set, the agent is asked only for that key:

```console
config        /etc/goft/goft.yaml                                                          OK

job           invoice-upload                                                               send
local         /data/out/invoice                                                            OK  readable and writable
resolve       host = invoice-sftp                                                          (yaml)
resolve       port = 22                                                                    (yaml)
resolve       user = uploader                                                              (yaml)
resolve       private_key = /home/svc-transfer/.ssh/id_invoice                             (yaml)
resolve       ssh_agent = /run/user/1000/ssh-agent.sock (offers 1 of the 2 keys it holds)  (env)
resolve       known_hosts = /home/svc-transfer/.ssh/known_hosts                            (yaml)
connect       sftp://invoice-sftp:22/upload/invoice                                        OK
send (write)  writable                                                                     OK
```

An agent that cannot be reached is a warning, and the job goes on without it:

```console
config        /etc/goft/goft.yaml                                OK

job           invoice-upload                                     send
local         /data/out/invoice                                  OK  readable and writable
resolve       host = invoice-sftp                                (yaml)
resolve       port = 22                                          (yaml)
resolve       user = uploader                                    (yaml)
resolve       password = REDACTED                                (yaml)
resolve       known_hosts = /home/svc-transfer/.ssh/known_hosts  (yaml)
warning       the ssh-agent at /run/user/1000/ssh-agent.sock cannot be used, so none of its keys are offered: dial unix /run/user/1000/ssh-agent.sock: connect: no such file or directory
connect       sftp://invoice-sftp:22/upload/invoice              OK
send (write)  writable                                           OK
```

**For a service**, there is no login session and so no `SSH_AUTH_SOCK`. Run an agent under the service's account and name its socket in `ssh_agent`, or give the job a key file of its own.

**On Windows**, start the agent service once from an elevated PowerShell, and add the key as the account that runs goft, since the agent keeps the keys of each account apart:

```powershell
Set-Service ssh-agent -StartupType Automatic
Start-Service ssh-agent
ssh-add $env:USERPROFILE\.ssh\id_ed25519
```

## Host keys

goft connects only to a server whose host key is in `known_hosts`. It never asks; a server it does not know is an error.

The file is the job's `known_hosts`, or `UserKnownHostsFile` from `~/.ssh/config`, or `~/.ssh/known_hosts`. To add a server, connect once with `ssh` under the account that runs goft, and check the fingerprint it shows.

| Setting | A server that is not listed | A server whose key has changed |
|---|---|---|
| default | Refused | Refused |
| `StrictHostKeyChecking accept-new` in `~/.ssh/config` | Accepted and recorded | Refused |
| `StrictHostKeyChecking no`, or `insecure_skip_host_key_check: true` in the job | Accepted | Accepted |

goft logs a warning for the last two. Without the check, goft cannot tell the server from someone posing as it, so use the last one for testing only.
