# goft documentation

[日本語](README-ja.md)

Start with the [README](../README.md) for what goft is, how to install it and a first transfer.

## Setting up

- [Configuration](configuration.md): every setting with its default, how the file is found and checked, editor support, upgrading
- [Connecting to a server](connections.md): where credentials come from, FTP, FTPS, SMB, copying between local directories, timeouts, bandwidth
- [SFTP](sftp.md): keys, ssh-agent, host keys, `~/.ssh/config`
- [Running as a service](service.md): systemd, Windows, locks, stopping
- [Running at set times](schedule.md): cron expressions, cron, systemd timers, the Windows Task Scheduler

## Understanding a run

- [Commands and output](commands.md): commands, flags, exit status, what the console shows
- [How a file is transferred](transfer.md): which files are chosen, verification, renaming, retries
- [Keeping a copy in step](sync.md): sending only what changed, deleting what is gone
- [The log](logging.md): records, fields, levels, rotation, queries
- [Troubleshooting](troubleshooting.md): symptoms, causes and remedies

## Working on goft

- [Development](development.md): building, testing, releasing, keeping these pages true

[goft.example.yaml](../goft.example.yaml) is an annotated configuration to copy from, and [schema/goft.schema.json](../schema/goft.schema.json) describes the format to an editor.

Every page has a Japanese version beside it, with `-ja` at the end of its name. The sample output comes from real runs, with paths, host names, ports and user names rewritten.
