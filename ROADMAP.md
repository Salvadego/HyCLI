# HyCLI / hac / hac.nvim roadmap

Goal: everything HAC can do, plus the remote-facing features of the EPAM SAP Commerce IntelliJ
plugin, from the terminal (HyCLI), from Neovim (hac.nvim), and from agents (MCP). All three share
one engine: the `hac` Go library.

## 1. Architecture first

Today three things drift apart:

- HyCLI's root module is on `hac v1.1.4`. The impex plugin is on `v1.1.6`. hac.nvim is on a May
  pseudo-version (`v0.0.0-20260507013105-d394ed842f96`).
- Every plugin repeats `internal/client.go`, its root flags and its env-var setup, each with a
  different timeout. Flex uses the library default, script 5m, impex 100s inside a 2h context and
  hac.nvim 10m.
- hac.nvim reads `~/.config/hycli/config.yaml` with `yq`, so it breaks whenever the YAML layout
  changes.

Target layout:

```
hac (Go library)        one service per HAC capability; sessions, CSRF, re-login, replicas,
                        timeouts, Groovy templates (go:embed), typed JSON results
  ├── hycli             one binary, one cobra subcommand per service; the hycli-* plugin
  │                     discovery stays for third-party extensions
  ├── hycli mcp         MCP server over the same services (stdio), for Claude and other agents
  └── hac-nvim (Go)     JSON-RPC methods that map 1:1 onto the services; Lua stays a thin UI
```

Rules for the library:

- **Session:** cookies and CSRF are cached per client and per replica in `$HYCLI_STATE_HOME`.
  The client retries once when it gets a 403 or 405, or a 302 redirect to `/login`. This is what
  EPAM does in `HacHttpClient.kt`.
- **Config:** the library reads the HyCLI config itself (`hac.LoadProfile(name)`), so neither
  hac.nvim nor scripts parse YAML on their own. `hycli config current -o json` is there for
  everything else.
- **Per-client settings:** `timeout`, `sessionCookieName`, `sslProtocol`, `skipTLSVerify`
  (default false), `passwordCmd` (or the OS keyring) and `replicas`.
- **Groovy templates:** each template is embedded, versioned, and states its output contract in a
  header comment. Parameters go in as Base64-encoded JSON, and results come back from
  `JsonOutput.toJson`. A file of the same name in `$HYCLI_SCRIPT_HOME/overrides` replaces the
  embedded one.
- **Errors:** every result has a single `Err` field. HyCLI exits non-zero on a flex exception, a
  Groovy stacktrace or an impex error.
- **Limits:** every call has a context deadline, every response body goes through an
  `io.LimitReader`, and every batch has a maximum count.

Install story (one binary makes this easy):

- GoReleaser builds for linux, darwin and windows on amd64 and arm64, with GitHub releases and
  checksums.
- `curl -fsSL .../install.sh | sh` installs into `~/.local/bin`. Later: AUR, a Homebrew tap and
  `go install`.
- `hycli doctor` checks the PATH, the config, each client's login, the scripting-console
  permission and the shell completion.
- hac.nvim's `build()` downloads the matching release binary instead of requiring Go.

## 2. Feature matrix

Legend for the **Via** column. **E** is a dedicated HAC endpoint. **G** is an embedded Groovy
template. **C** is the CCv2 API. **L** is local only. Endpoint paths come from a local HAC
(2211-jdk21.17), with HAC served at the root (`https://localhost:9002/`, not `/hac`). The full
list is in the appendix.

### Console

| Feature | Via | HyCLI | hac.nvim | Notes |
|---|---|---|---|---|
| FlexibleSearch / SQL | E `/console/flexsearch/execute` | ✓ (add `--locale --data-source --user`, `--commit` on query) | ✓ | Mirror EPAM's params |
| Polyglot query | G | `flex polyglot` | `:HacRun` on `.pgq` | EPAM `polyglotQuery` |
| Flex result transform | L | `-o table\|json\|csv\|md\|impex` | Result buffer | EPAM `flexibleSearch/transform`; "impex" output turns rows into an INSERT_UPDATE header |
| Groovy scripting | E `/console/scripting/execute` | ✓ | ✓ | Base64 params; `--exceptions simple\|full` |
| Groovy on web context | G (`executeOnWebContext`) | `script run --web-context /storefront` | Picker | `script web-contexts` lists them |
| Spring beans | G | `beans list [--context]` | Already `:HacBeans` | Feeds the Groovy LSP |
| Script library | L + E `/console/scripting/{save,load,delete}` | `script template` ✓, `script remote ls\|pull\|push` | Telescope picker | Sync with scripts saved in HAC |
| Impex import | E `/console/impex/import` | ✓ | ✓ | Expose the form fields: `validationEnum` (IMPORT_STRICT/IMPORT_RELAXED), `legacyMode`, `enableCodeExecution`, `maxThreads`, `encoding`, `distributedMode`, `sldEnabled` |
| **Batch impex** | E | `impex import a.impex dir/ 'glob/*.impex'` | Run all in a folder | Sorted order, one login, stop at first failure unless `--continue-on-error`, summary table, `--dry-run` = validate |
| Impex validate | E `/console/impex/import/validate` | `impex validate` | Diagnostics on save | Parse `data-level`/`data-result` |
| Impex zip upload | E `/console/impex/import/upload` | ✓ (uncommitted) | — | |
| Impex export | E | ✓ | — | |
| Impex monitor | G/E | `impex jobs [--follow]` | Floating window | EPAM `impex/monitoring` |
| Search restrictions | G (`user-search-restrictions`) | `flex restrictions --user X --type Y` | Virtual text | EPAM `FlexibleSearchShowRestrictionsAction` |

### Platform

| Feature | Via | HyCLI | hac.nvim |
|---|---|---|---|
| Configuration get / set / delete / list / diff | E: `/platform/config` (HTML table), `/platform/config/valuechanged` (`key`,`val`), `/platform/configdelete` | `config-prop get\|set\|rm\|ls [--grep]`, `config-prop diff clientA clientB` | `:HacConfig` buffer |
| PK analyzer | E (already in `hac`: `PKAnalyzer.Analyze`) | `pk <pk>` → type, cluster, creation time | `K` on a PK under the cursor |
| PK → item dump | G | `pk show <pk> [--attrs]` | Hover |
| Extensions | E: `/platform/extensions` (HTML), `/platform/extensions/dependency` | `ext ls` | — |
| Tenants | E: `/tenants` (HTML) | `tenant ls` | — |
| Initialize / update | E: `/platform/init/data`, `/platform/init/pendingPatches`, `/platform/init/execute`, `/initlog/log`, `/platform/dryrun/*` | `system update --dry-run` (behind a confirmation prompt, refuses on PRD) | — |
| Cluster / nodes | E: `/monitoring/cluster/data` (JSON), `/monitoring/cluster/ping` + `ROUTE` cookie | `cluster ls`, global `--replica`, `--all-replicas` | Replica picker |
| Log4j levels | E `/platform/log4j/changeLevel` | ✓ change; add `log ls`, presets (`log preset save/apply`) | Logger picker |
| Log tail | G (HAC has no tail endpoint; `/platform/support/data` lists log files) | `log tail --follow --grep` | Split buffer |

### Monitoring and maintenance

| Feature | Via | HyCLI | hac.nvim |
|---|---|---|---|
| Cache stats / clear | E: `/monitoring/cache` (HTML), `/monitoring/cache/regionCache/clear` | `cache ls`, `cache clear <region>` | — |
| Memory / GC | E: `/monitoring/memory/data` (JSON), `/monitoring/memory/gc` | `mon memory`, `mon gc` | — |
| Thread dump | E: `/monitoring/threaddump/start`, `/update`, `/download`, `/stop`; G fallback | `mon threads [--grep]` | Buffer |
| DB pools / table sizes / JDBC log | E: `/monitoring/database/allinfo`, `/tablesizes`, `/logs` (JSON) | `mon db`, `mon tables --top 20`, `mon jdbc-log on\|off` | — |
| Cronjobs | E: `/monitoring/cronjobs/data` (running, JSON), `/monitoring/cronjobs/abort`; G to start/list all | `cron ls [--status RUNNING]`, `cron run\|abort <code>`, `cron logs <code>` | Picker |
| Business processes | G | `process ls`, `process show <code>`, `process repair` | — |
| Type system (remote) | G (`typeService`) | `type ls`, `type show Product`, `type attrs Product` | Replaces the `FetchTypeAndAttributes` heuristic |
| Solr | E `/console/solr` + Solr HTTP | `solr cores`, `solr query`, `solr reindex <config>` | — |
| Suspend / resume, running ops | E: `/monitoring/suspendresume/status` (JSON), `/suspendtoken`, `/suspend` | `mon ops`, `system suspend\|resume` | — |
| JMX | E: `/monitoring/jmx/data` (JSON), `/monitoring/jmx/toggle` | `mon jmx [--grep]` | — |
| Performance | E: `/monitoring/performance/{overall,sql,sqlmax,linpack}` | `mon perf` | — |
| Encryption keys | E: `/maintain/keys/*`, `/console/encrypt`, `/console/decrypt` | `keys ls`, `encrypt`/`decrypt` | — |
| Support zip | E: `/platform/support/data`, `/zip`, `/zip/download` | `support zip -o file` | — |
| Media | G | `media get <code> -o file`, `media url` | — |
| Cleanup / orphaned types | E: `/maintain/cleanup/{media,types,typesystem}/remove` (page JS reads `/maintenance/cleanup/*/data`) | `maint orphans` | — |

### CCv2 (EPAM `ccv2` module; Cloud Portal API, token in the keyring)

`ccv2 env ls`, `ccv2 build ls|create|get|logs`, `ccv2 deploy <build> --env`,
`ccv2 deploy status`, `ccv2 endpoints ls`, `ccv2 maintenance on|off`, `ccv2 pod restart`,
`ccv2 backups ls`, `ccv2 unscramble-log`.

### Agents

`hycli mcp` exposes the same set of tools as EPAM's MCP module (`execute_flexible_search`,
`execute_groovy`, `execute_impex`, `list_loggers`, `get_type_system`, `solr_list_cores`,
`ccv2_*`, ...), with write tools behind an explicit `commit` argument. It replaces copy-pasting
`hycli` commands into Claude.

### Neovim-only niceties

- The Groovy LSP launcher already exists (`java/HacGroovyLS.java`). Feed it from
  `hycli beans ls -o tsv` instead of a custom path.
- Impex: header completion from `type attrs`, validation diagnostics, and "run statement under
  the cursor".
- Flex: completion for `{Type.attr}` that's already there, a `:HacExplain` that shows the
  generated SQL, and paging through results.
- A result viewer with sort and filter, which yanks a row as JSON.

## 3. Phases

Status (2026-12-09): phase 1 is done except the single module/binary; phase 2 is done
(`prop`, `pk`, `log ls/files/tail`, `cron`, `type`, `template`, `impex validate`, the
flex options) in HyCLI and hac.nvim, plus `install.sh`, `hycli install` and
`hycli doctor`. Not done from phase 2: logger presets (`log preset save/apply`).
`log tail` captures events in memory through a temporary Log4j2 appender, so it works on
CCv2 (no log files there); file tailing stays behind `--file`.

1. **Foundation:** one module and one binary; the library does session persistence, re-login,
   per-client config and the template runner; errors become exit codes; the install script and
   `doctor`. hac.nvim moves to the same `hac` version.
2. **Daily drivers:** batch impex and validate, `config-prop`, `pk`, `log ls/tail/presets`,
   `cron`, `type`, and the flex options.
3. **Cluster and context:** replicas, web contexts, beans, search restrictions, the impex monitor.
4. **Ops:** cache, memory, threads, Solr, media, business processes.
5. **Agents and cloud:** `hycli mcp`, then CCv2.

Every phase ships in HyCLI first, then in hac.nvim (RPC method + Lua command), then in MCP,
because each layer only wraps the library.

## Appendix: HAC endpoints (local 2211-jdk21.17)

Found by logging in (`/login` → `POST /j_spring_security_check`) and reading each page's
`data-*url` attributes and JavaScript. Write endpoints were found in the page markup but never
called. **JSON** means a GET returned JSON.

| Area | Read | Write / action |
|---|---|---|
| About | `/platform/about` **JSON** (server, os, CPUs, platform version) | |
| Config | `/platform/config` (HTML table, ~3.5k rows) | `/platform/config/valuechanged` (`key`,`val`), `/platform/configdelete`, `/platform/config/edited`, `/applyedited`, `/resetedited`, `/platform/config/lock` |
| Extensions | `/platform/extensions` (HTML) | `/platform/extensions/dependency` |
| License, system, jars | `/platform/license`, `/platform/system`, `/platform/jars` (HTML) | |
| Init / update | `/platform/init/data` **JSON**, `/platform/init/pendingPatches` **JSON**, `/initlog/log` **JSON** | `/platform/init/execute`, `/platform/dryrun/{preview,execute,download}`, `/platform/dumpConfiguration` |
| Log4j | `/platform/log4j` | `/platform/log4j/changeLevel` |
| PK analyzer | | `/platform/pkanalyzer/analyze` (`pkString`) |
| Support | `/platform/support/data` **JSON** (log files) | `/platform/support/zip`, `/zip/download`, `/zip/send` |
| Cache | `/monitoring/cache` (HTML) | `/monitoring/cache/regionCache/clear` |
| Cluster | `/monitoring/cluster/data` **JSON** | `/monitoring/cluster/ping` |
| Cronjobs | `/monitoring/cronjobs/data` **JSON** (running jobs) | `/monitoring/cronjobs/abort` |
| Database | `/monitoring/database/allinfo`, `/tablesizes`, `/logs` **JSON** | `/params`, `/reset`, `/clearlog`, `/analyzeLog`, `/stacktrace`, `/logs/download` |
| JMX | `/monitoring/jmx/data` **JSON** | `/monitoring/jmx/toggle` |
| Memory | `/monitoring/memory/data` **JSON** | `/monitoring/memory/gc` |
| Performance | | `/monitoring/performance/{overall,sql,sqlmax,linpack}` |
| Suspend / resume | `/monitoring/suspendresume/status` **JSON** | `/suspendtoken`, `/suspend` |
| Thread dump | | `/monitoring/threaddump/{start,update,download,stop}` |
| Cleanup | (`/maintenance/cleanup/*/data` in page JS) | `/maintain/cleanup/{media,types,typesystem}/remove` |
| Keys | `/maintain/keys/creditcards/unencrypted`, `/maintain/keys/migration/data` | `/maintain/keys/generate`, `/creditcards/encrypt`, `/creditcards/checkencryption`, `/migration/migrate` |
| Deployments | `/maintain/deployments` (HTML) | |
| Tenants | `/tenants` (HTML) | `/tenants/<id>/edit` |
| Scripting | | `/console/scripting/{execute,save,load,delete,upload}` |
| FlexibleSearch | | `/console/flexsearch/execute` (`flexibleSearchQuery`/`sqlQuery`, `maxCount`, `user`, `locale`, `dataSource`, `commit`) |
| Impex | `/console/impex/allTypes`, `/console/impex/typeAndAttributes` | `/console/impex/import`, `/import/validate`, `/import/upload`, `/console/impex/export` |
| Encrypt | | `/console/encrypt`, `/console/decrypt` |

Notes:
- The CSRF token is in `<meta name="_csrf">` on every page and goes back as `X-CSRF-TOKEN`.
- The `hac` library already covers flexsearch, scripting execute, impex import/upload/export/
  typeAndAttributes, log4j changeLevel and pkanalyzer. Everything else above is new.
- `/platform/config` has no JSON view. Parse the table rows (`<tr id="<key>">`) or read
  properties with a Groovy template (`Config.getAllParameters()`).
