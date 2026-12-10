# HyCLI

<!--toc:start-->
- [HyCLI](#hycli)
  - [Features](#features)
  - [Binaries](#binaries)
  - [Quick Start](#quick-start)
    - [Create a client configuration](#create-a-client-configuration)
    - [Select active client](#select-active-client)
    - [List configured clients](#list-configured-clients)
    - [Inspect active client](#inspect-active-client)
  - [FlexibleSearch](#flexiblesearch)
  - [Impex](#impex)
  - [Scripts](#scripts)
  - [Plugins](#plugins)
  - [Configuration File](#configuration-file)
  - [Installation](#installation)
    - [Requirements](#requirements)
    - [Build](#build)
    - [Auto completion](#auto-completion)
    - [Test connectivity](#test-connectivity)
  - [Contributing](#contributing)
    - [Guidelines](#guidelines)
    - [Code Style](#code-style)
    - [Adding plugins](#adding-plugins)
    - [Submitting changes](#submitting-changes)
<!--toc:end-->

Command-line client for the **SAP Hybris Administration Console (HAC)**.

It manages HAC client configurations and provides sub-CLIs for FlexibleSearch,
Impex and Script execution. It also supports external plugins.
Meaning you can create your own commands and plugins.

## Features

* Manage multiple HAC client profiles
* Auto-export active client to environment variables
* FlexibleSearch execution (SQL and FS)
* Impex import and export
* Groovy / JavaScript / Beanshell script execution
* Configuration properties: get, list, set, remove, diff between clients (`hycli prop`)
* Type system browser (`hycli type`), cronjobs (`hycli cron`), PK decoder (`hycli pk`)
* Loggers and server log tail with follow (`hycli log ls|files|tail`)
* Bundled Groovy templates you can run or override (`hycli template`)
* `hycli doctor` checks the setup; `hycli install` builds and updates plugins
* Plugin discovery via `hycli-*` executables

## Binaries

This repository contains `hycli` and four bundled plugins:

| Tool     | Description                                                              |
| -------- | ------------------------------------------------------------------------ |
| `hycli`  | Core CLI: client configs, prop, type, cron, pk, template, doctor, install |
| `flex`   | FlexibleSearch / SQL client                                              |
| `impex`  | Impex import (batch), validate and export                                |
| `log`    | Loggers, log levels, server log files and tail                           |
| `script` | Script execution client                                                  |

## Quick Start

### Create a client configuration

```bash
hycli config add \
  --client local \
  --address https://localhost:9002/hac \
  --user admin \
  --password nimda
```

### Select active client

```bash
hycli config select --client local
```

### List configured clients

```bash
hycli config list
```

### Inspect active client

```bash
hycli config current
```

After selecting, environment variables are exported automatically:

* HYCLI_CLIENT_URL
* HYCLI_CLIENT_USER
* HYCLI_CLIENT_PASSWORD
* HYCLI_CLIENT_NAME

These are consumed by `flex`, `impex`, `script`, and plugins.

## FlexibleSearch

Run a FlexibleSearch query:

```bash
hycli flex query "SELECT {pk} FROM {Product}" --max 10 --output json
```

SQL-only:

```bash
hycli flex query "SELECT {pk} FROM {Product}" --sql
```

Run raw SQL:

```bash
hycli flex sql "SELECT * FROM products" --max 100
```

## Impex

Import:

```bash
hycli impex import --file sample.impex
```

Export:

```bash
hycli impex export --file export.impex --output result.zip
```

## Scripts

Run Groovy by file:

```bash
hycli script run --file hello.groovy
```

Run inline:

```bash
hycli script run "print 'Hello world'"
```

Choose script type:

```bash
hycli script run --file my.js --type javascript
```

## Platform

```bash
hycli prop get build.version                 # one key: the bare value
hycli prop ls mail. --regex '.*port'         # list by prefix / regex
hycli prop set my.flag true                  # runtime only: lost on restart
hycli prop rm my.flag
hycli prop diff Prod Stage --prefix solr.    # what differs between two clients

hycli type ls Prod                           # types by prefix
hycli type show Product -a price             # hierarchy, table, attributes

hycli cron ls --status RUNNING
hycli cron run myCronJob                     # starts it asynchronously
hycli cron abort myCronJob
hycli cron logs myCronJob -l 200             # newest log file (unzipped) or job logs

hycli pk 8796093055008 --item                # type, cluster, creation; the item's attributes

hycli log ls de.hybris                       # loggers and their level
hycli log tail -f --level WARN               # follow the server log (any server, CCv2 too)
hycli log tail -f --grep Exception -o json   # one JSON event per line
hycli log capture start|status|stop          # the in-memory capture behind tail
hycli log tail --file -n 200                 # a log file instead, where one exists
hycli log files                              # *.log files on the server

hycli template ls                            # bundled templates
hycli template run type_info -p code=Product
```

### How `log tail` works

HAC has no log endpoint, and CCv2 writes no log files, so `log tail` captures
log events inside the server: the first call adds a temporary Log4j2 appender
(`hycliCapture`) to the running JVM, with a ring buffer bounded by `--buffer`
(8 Mi characters by default). Each poll returns the events after the last one
seen. The appender switches itself off and drops its buffer after `--ttl`
(15m) without reads, and the next request removes it; `hycli log capture stop`
removes it at once.

* It only sees events logged after it started: `hycli log capture start` ahead
  of time collects some history.
* It reads the node that answers. On a cluster each node keeps its own capture;
  the host is printed, and switching nodes is handled (each has its own position).
* On production clients (`production: true` in the config, or a name/address
  containing prd, prod or -p1-) starting a capture needs `--yes`.
* `--file` tails a file in the server's log directory instead (history, but only
  on servers that write log files).

Every list command takes `-o json`. These commands run small read-only Groovy
templates (except `prop set/rm`, `cron run/abort`), so they need the scripting
console. `hycli template show NAME` prints one; copy it to
`~/.local/share/hycli/templates/NAME.groovy` to change it.

## Plugins

Any executable named `hycli-*` becomes an extension command.

Examples:

* `/usr/local/bin/hycli-stats`
* `~/.local/share/hycli/plugins/hycli-check`

Plugins receive all arguments. Shell completion is supported if the plugin implements `__complete`.

## Configuration File

Stored in:

```bash
$HOME/.config/hycli/config.yaml
```

Example content:

```yaml
defaultClient: local
clients:
  local:
    address: https://localhost:9002/hac
    user: admin
    password: nimda
```

The file is auto-generated if missing.

---

## Installation

### Requirements

* Go 1.25+ and git (hycli builds from source)

### Install

```bash
curl -fsSL https://raw.githubusercontent.com/Salvadego/HyCLI/master/install.sh | sh
```

or, from a checkout, `./install.sh`. It builds `hycli` into `$(go env GOPATH)/bin`
(`HYCLI_BIN_DIR` to change it), the plugins into `~/.local/share/hycli/plugins`
(searched before `$PATH`), and runs `hycli doctor`.

### Update, add or remove plugins

```bash
hycli install --all hycli            # update hycli and every bundled plugin
hycli install flex log               # some plugins
hycli install --ref v1.3.0 impex     # a branch or tag
hycli install --source . --all       # from a local checkout
hycli plugin ls                      # installed, shadowed and missing plugins
hycli plugin uninstall log
```

### Check the setup

```bash
hycli doctor            # config, permissions, plugins, tools, login + script on the client
hycli doctor --all      # check the connection to every client
```

### Auto completion

Add to your shell configuration:

```bash
## if you use bash
source <(hycli completion bash)

## if you use zsh
source <(hycli completion zsh)

## if you use fish
hycli completion fish | source
```

Reload your shell to apply.

### Test connectivity

```bash
hycli config add --client test --address https://localhost:9002 --user admin --password nimda
hycli config select --client test
hycli doctor
hycli flex query "SELECT {pk} FROM {Product}" --max 5
```

---

## Contributing

### Guidelines

* Use Go modules
* Keep commands consistent with Cobra flag naming
* Always respect environment variables exported by `hycli`
* New command sets should live in `cmd/<name>` or external plugins

### Code Style

* Run `go fmt ./...`
* Run `go vet ./...`
* Favor composable commands and shared utilities

### Adding plugins

To add a plugin:

1. Create an executable named `hycli-<name>`
2. Put it in:

   * `$HOME/.local/share/hycli/plugins`, or
   * anywhere in `$PATH`
3. HyCLI will discover it automatically:

   ```bash
   hycli <name> ...
   ```

For shell completion, implement handling of:

```bash
__complete
```

Your plugin should optionally output completion candidates line-by-line and end with an
optional directive like `:1`.


### Submitting changes

* Create a feature branch
* Open a pull request with a short description

