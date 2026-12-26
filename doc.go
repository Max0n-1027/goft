/*
Goft transfers files between a local directory and an FTP, FTPS, SFTP or SMB
server, or a second directory on the same machine, and verifies every file it
transfers. One process runs all the jobs of a YAML configuration, as a service
that keeps watching or once from the command line, and records the outcome of
every file as JSON Lines.

Usage:

	goft [flags]                      run every enabled job until stopped
	goft --run-once <job> [flags]     run a job once; repeat for several
	goft --dry-run [flags]            list what would be done, without doing it
	goft <command> [flags]

The commands are:

	jobs [job...]         check the configuration and list its jobs, or show the
	                      settings the named ones run with
	test [job...]         check the configuration, then connect as the jobs would
	schema                print the JSON Schema of the configuration
	completion <shell>    print a completion script for bash, zsh, fish or powershell
	version               print the version, commit and build date
	help [command]        print help

The flags are:

	-c, --config path     the configuration file
	    --run-once job    run this job once and exit
	    --dry-run         list what would be transferred or deleted, and stop
	    --log-level level use debug, info, warn or error in place of every log.level
	    --console         print readable output, also as a service
	    --no-console      print none
	    --lang language   speak en or ja

--run-once and --dry-run belong to goft itself, the others to any command.
Without --config, goft looks for goft.yaml in the current directory, then for
goft/goft.yaml in the user's configuration directory, then for
/etc/goft/goft.yaml, or %ProgramData%\goft\goft.yaml on Windows.

# Transferring a file

A send job takes files from the local directory to the remote side, a recv job
from the remote side to the local directory. Both work alike. For each file at
the source that include and exclude select, goft

 1. waits until its size and modification time have stayed the same for
    stable_duration,
 2. writes it at the destination under a temporary name, <name>.goft.tmp,
 3. verifies the copy: by default it reads it back and compares xxHash,
 4. renames it to its final name,
 5. leaves, deletes or moves the source file, as post_action says, and
 6. records the outcome in the log.

A file is therefore complete and verified by the time it appears under its own
name, and a source file is deleted or moved only after that. A process that is
killed leaves at most a temporary file, which a later attempt overwrites. A source
file that changes while it is being read is not published, and stays where it is.

A file that fails is tried again over a new connection, as retry says, unless
the error would only repeat itself. It does not keep the others from being
transferred.

on_exists decides what happens when the name is taken: skip, overwrite or
update. With update, a file is sent when its size or modification time differs
from the copy's, and delete_extraneous deletes what the source no longer has.
Together they keep the destination in step with the source, as rsync --times
--delete does. max_delete limits how much one cycle may delete.

# Configuration

A minimal configuration:

	jobs:
	  - name: invoice-upload
	    direction: send
	    local:
	      path: /data/out/invoice
	    remote:
	      protocol: sftp
	      host: sftp.example.com
	      user: uploader
	      path: /upload/invoice

job_files names more files to read jobs from, and service holds the settings of
the process: its own log and the directory of the locks. ${NAME} in a value is
replaced from the environment, and a relative path is resolved against the
directory of the file it is written in.

Every file is checked against the JSON Schema that "goft schema" prints, and the
jobs are then checked one by one and against each other. A single mistake stops
goft before any job starts.

A user and password that are left out are taken from the Windows Credential
Manager, then from ~/.netrc for ftp and ftps. sftp reads ~/.ssh/config, signs in
with the keys it names, those in ~/.ssh and those in ssh-agent, and connects
only to servers in known_hosts. ftps always verifies the server's certificate.
"goft test" shows which settings were used and where each came from.

# Running as a service

Without --run-once, goft runs every enabled job side by side, each in cycles
poll_interval apart. A job with a schedule, a cron expression such as
"0 2 * * 1-5", runs at those times instead, by the machine's clock.

Either all of them start or none does. On Ctrl+C, SIGTERM or a stop from the
Windows service manager, goft starts no new file, finishes those under way and
exits.

A job is locked while it runs, and a log file while a process may write to it. A
second process that tries to run the job, or to write to the file, is refused.

On Windows, goft is registered as a service with sc.exe or New-Service:

	sc.exe create goft binpath= "C:\goft\goft.exe -c C:\ProgramData\goft\goft.yaml" start= auto

# Output

The log is the record: JSON Lines, always in English, one file for each job and
one for the service. Without log.path it goes to stdout, or to stderr while the
readable output is on.

The readable output is for a person watching. It is on for --run-once and
--dry-run and off for the service. It is in English or Japanese, as are help,
"goft test" and error messages: --lang decides, then GOFT_LANG, then the locale,
then on Windows the display language.

# Exit status

	0  everything went through, or the service was stopped
	1  a file failed, or a deletion failed or was refused by max_delete
	2  the run could not start or finish: a mistake in the configuration or on
	   the command line, no connection, a job or a log file another process is
	   using, or an interruption

With several jobs, the worst status counts.

# More

README.md introduces goft, and docs/README.md is the index of the full
documentation, in English and Japanese. goft.example.yaml is a configuration to
start from.
*/
package main
