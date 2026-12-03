# Go, SQLite and parts receipts as files

The app runs as one Docker container on the mechanic's NAS and has one user. It is written in Go with a pure-Go SQLite driver. It keeps its records in one SQLite file and stores parts receipts as files in a folder beside that file. A backup is then a copy of one file and one folder, and the Go program builds with no C compiler.

Go's standard library cannot read HEIC photos or draw PDF pages, and both need converting when a parts receipt is attached. Command-line tools inside the Docker image do that work, and the Go program runs them.

## Considered options

- C libraries linked into the Go program. They would do the same conversions with no separate tools to run, and the build would then need a C compiler and those libraries.
