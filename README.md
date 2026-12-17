<div align="center">

  <a href="https://vulnerabletarget.com">
    <picture>
      <source media="(prefers-color-scheme: dark)" srcset="assets/brand/onion-cross-dark.svg">
      <img src="assets/brand/onion-cross-light.svg" alt="Vulnerable Target" width="240" height="240">
    </picture>
  </a>

  <h1>vt</h1>

Spin up vulnerable targets from your terminal 🎯

[![Go Version](https://img.shields.io/github/go-mod/go-version/HappyHackingSpace/vt?style=flat-square)](https://go.dev/)
[![License](https://img.shields.io/github/license/HappyHackingSpace/vt?style=flat-square)](LICENSE.md)
[![Release](https://img.shields.io/github/v/release/HappyHackingSpace/vt?style=flat-square)](https://github.com/HappyHackingSpace/vt/releases)
[![Discord](https://img.shields.io/badge/Discord-Join-7289DA?style=flat-square&logo=discord&logoColor=white)](https://discord.happyhacking.space)

</div>

> [!CAUTION]
> **This project is in active development.** Expect breaking changes with releases. Review the [release changelog](https://github.com/HappyHackingSpace/vt/releases) before updating. **vt** creates intentionally vulnerable environments - always run in isolated networks (VMs/sandboxes) and never expose to the internet.

---

## Table of Contents

- [Features](#features)
- [Installation](#installation)
- [Quick Start](#quick-start)
- [Usage](#usage)
- [Templates](#templates)
- [Playbooks](#playbooks)
- [What can you do with vt?](#what-can-you-do-with-vt)
- [Documentation](#documentation)
- [Architecture Blueprint](#architecture-blueprint)
- [Star History](#star-history)
- [Contributors](#contributors)
- [Community](#community)
- [License](#license)

---

## Features

| | Feature | Description |
|:--:|---------|-------------|
| 🐳 | **Docker Compose** | Container orchestration for vulnerable environments |
| 📦 | **Templates** | Community-curated vulnerable targets from [vt-templates](https://github.com/HappyHackingSpace/vt-templates) |
| 📓 | **Playbooks** | Group multiple templates into training scenarios and run them together |
| 📊 | **State Tracking** | Track and manage running deployments |
| 🔍 | **Inspect** | View detailed info (CVE, CVSS, CWE, PoC, remediation) for any template or playbook |
| 🔄 | **Auto-Update** | Sync templates from remote repository |

---

## Installation

### Prerequisites

- Go 1.25.6+
- Docker & Docker Compose

### Install with Go

```bash
go install github.com/happyhackingspace/vt/cmd/vt@latest
```

### Build from Source

```bash
git clone https://github.com/HappyHackingSpace/vt.git
cd vt
go build -o vt cmd/vt/main.go
mv vt /usr/local/bin/  # Optional: add to PATH
```

---

## Quick Start

```bash
# 1. Browse available templates
vt template --list

# 2. Start a vulnerable environment
vt start --id vt-dvwa

# 3. Access the target at http://localhost:80
```

> [!NOTE]
> `vt` publishes lab ports on `127.0.0.1` only, so a vulnerable lab is not reachable from your network. A port that a template binds to an explicit host IP keeps that IP. This default is in releases after `v0.0.11`. If Docker runs in a VM or on a remote host, reach the lab from that machine or through a tunnel.

---

## Usage

<details>
<summary><b>Command Reference</b></summary>

**Templates**

| Command | Description |
|---------|-------------|
| `vt list` | List all available templates |
| `vt list --filter <term>` | Filter templates by substring match on ID and name (case-insensitive) |
| `vt list --tags <a,b>` | Filter templates by tags (exact case-insensitive match, any tag matches) |
| `vt template --list` | List all available templates |
| `vt template --list --filter <tag>` | Filter templates by tag |
| `vt template --update` | Update templates from remote repository |

**Environments**

| Command | Description |
|---------|-------------|
| `vt start --id <template-id>` | Start a vulnerable environment and print where it listens |
| `vt stop --id <template-id>` | Stop an environment |
| `vt ps` | List all environments with their status (`running`, `degraded`, `exited`) and addresses |
| `vt inspect --id <template-id>` | Show full details for a template |

**Playbooks**

| Command | Description |
|---------|-------------|
| `vt playbook list` | List all available playbooks |
| `vt playbook run --id <playbook-id>` | Start all templates in a playbook |
| `vt playbook stop --id <playbook-id>` | Stop all templates in a playbook |

**Global Flags**

| Flag | Values | Description |
|------|--------|-------------|
| `-v, --verbosity` | `debug` `info` `warn` `error` `fatal` `panic` | Set log verbosity (default: `info`) |

</details>

### Examples

```bash
# List templates with SQL injection vulnerabilities
vt template --list --filter sqli

# List templates tagged sqli or xss whose ID or name contains "dvwa"
vt list --filter dvwa --tags sqli,xss

# Start DVWA (Damn Vulnerable Web App); the last lines show the address,
# for example "127.0.0.1:80 -> 80/tcp (<service>)"
vt start --id vt-dvwa

# Inspect a template — see CVE, CVSS, CWE, PoC, and remediation steps
vt inspect --id vt-dvwa

# Check running environments
vt ps

# Stop a specific environment
vt stop --id vt-dvwa

# Run an entire playbook (multiple targets at once)
vt playbook run --id vt-pb-1

# List all available playbooks
vt playbook list

# Stop all targets in a playbook
vt playbook stop --id vt-pb-1
```

---

## Templates

Templates are automatically cloned to `~/vt-templates` on first run.

| Template | Type | Description |
|----------|:----:|-------------|
| `vt-dvwa` | Lab | Damn Vulnerable Web Application |
| `vt-juice-shop` | Lab | OWASP Juice Shop |
| `vt-webgoat` | Lab | OWASP WebGoat |
| `vt-bwapp` | Lab | Buggy Web Application |
| `vt-mutillidae-ii` | Lab | OWASP Mutillidae II |

> **Want more?** Check out the [vt-templates repository](https://github.com/HappyHackingSpace/vt-templates) for all available templates and contribution guidelines.

---

## Playbooks

Playbooks let you start multiple vulnerable targets in one command — useful for structured training sessions or red-team labs that require several services running simultaneously.

```bash
# See what playbooks are available
vt playbook list

# Launch every target in a playbook
vt playbook run --id vt-pb-1

# Tear down the whole playbook when done
vt playbook stop --id vt-pb-1
```

Playbooks are defined as YAML files in the `playbooks/` directory of the templates repository. Each playbook specifies an ordered list of template IDs. If one template fails to start, `vt` skips it, continues with the rest, reports a summary of failures at the end and exits with code 1.

---

## What can you do with vt?

| Use Case | Template |
|----------|----------|
| Practice SQL Injection | [vt-dvwa](https://github.com/HappyHackingSpace/vt-templates/tree/main/labs/vt-dvwa) |
| Learn XSS Exploitation | [vt-dvwa](https://github.com/HappyHackingSpace/vt-templates/tree/main/labs/vt-dvwa) |
| Test OWASP Top 10 | [vt-juice-shop](https://github.com/HappyHackingSpace/vt-templates/tree/main/labs/vt-juice-shop) |
| Exploit Real CVEs | [vt-2025-29927](https://github.com/HappyHackingSpace/vt-templates/tree/main/cves/vt-2025-29927) |
| API Security Testing | [vt-webgoat](https://github.com/HappyHackingSpace/vt-templates/tree/main/labs/vt-webgoat) |
| Train Security Teams | [vt-mutillidae-ii](https://github.com/HappyHackingSpace/vt-templates/tree/main/labs/vt-mutillidae-ii) |

---

## Documentation

| | Resource | Description |
|:--:|----------|-------------|
| 📦 | [Templates](https://github.com/HappyHackingSpace/vt-templates) | Browse all available templates |
| 🤝 | [Contributing](./CONTRIBUTING.md) | Contribution guidelines |
| 🐛 | [Issues](https://github.com/HappyHackingSpace/vt/issues) | Report bugs or request features |

---

## Architecture Blueprint

### System Overview

`vt` (module `github.com/happyhackingspace/vt`) is a single Go binary. `cmd/vt/main.go` wires it in this order: `app.DefaultConfig` → `logger.NewWithLevel` + `logger.SetGlobal` → `registry.NewProviders` → `app.NewApp` → `cli.New(application).Run`. The Cobra commands in `internal/cli` that need a template call `App.LoadTemplates`, look up the template or playbook and hand them to a `pkg/provider.Provider` (today only `docker-compose`).

### Subdirectories & System Boundaries

- cmd: [./cmd](./cmd) - Executable entry point (`cmd/vt`, `package main`); wiring only, no business logic.
- internal: [./internal](./internal) - Private packages: `app` (dependency container + `DefaultConfig`), `banner` (banner, `AppVersion`), `cli` (Cobra command tree), `logger` (zerolog factory + `SetGlobal`).
- pkg: [./pkg](./pkg) - Public packages: `template` (load/validate templates and playbooks, clone/sync the templates repo) and `provider` (`Provider` interface, `registry`, `dockercompose` backend).

### Global Invariants

- Only the commands that need a template load the templates repository (`App.LoadTemplates`). `stop`, `ps`, `--help` and `--version` work without it.
- An invalid template or playbook is skipped with a warning. When two templates share an ID, the first one found is used.
- A command that fails, also in part, returns an error, and `main` exits with code 1.
- The provider map key, `Provider.Name()` and the provider key in a template `index.yaml` are the same name (`template.DockerComposeProvider`).
- A template ID starts with `vt-` and is also the Compose project name. `List`, `start` and `stop` touch only containers that carry the `vt.template-id` label.
- A template or playbook that holds control characters, or is a link out of its directory, is invalid.
- Dependency direction is mostly `cmd` → `internal` → `pkg`, with one exception: `pkg/provider/dockercompose/utils.go` imports `internal/app` and calls `app.DefaultConfig()`, so compose paths always use the default `TemplatesPath`, not `App.Config`. Provider implementations import `pkg/provider`, never the reverse.

### Global Side Effects

- Network + disk: if `$HOME/vt-templates` is missing, it is shallow-cloned from `https://github.com/HappyHackingSpace/vt-templates`; `vt template --update` moves it to the remote HEAD and keeps untracked files. The update stops with an error and changes no file when the path is not a git repository, has uncommitted changes, or has local commits. A clone is prepared in `$HOME/vt-templates.partial` and then renamed.
- Local Docker daemon: `start` builds images, pulls the ones that are missing locally, creates and starts compose stacks, keeps a stopped container whose configuration did not change, and binds published ports without a host IP to `127.0.0.1`; `stop` finds the stack by project name, without loading the template, and runs compose down with `Volumes: true` (volumes are deleted, also for a stack whose containers exited).
- Process-global state: the zerolog global logger is replaced at startup and on every command (`PersistentPreRunE`); `log.Fatal` in `main` exits the process.
- stdout: go-pretty tables, post-install instructions, lab addresses. stderr: logs, and the banner when stderr is a terminal.

### System Verification

- Run: `make test` (`go test -v -race -coverprofile=coverage.out -covermode=atomic ./...`). `pkg/template` and `pkg/provider/dockercompose` have `_test.go` files. Tests that need a Docker daemon are behind a build tag: `go test -tags docker ./pkg/provider/dockercompose/`.

---

## Star History

<a href="https://star-history.com/#HappyHackingSpace/vt&Date">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=HappyHackingSpace/vt&type=Date&theme=dark" />
    <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/svg?repos=HappyHackingSpace/vt&type=Date" />
    <img alt="Star History Chart" src="https://api.star-history.com/svg?repos=HappyHackingSpace/vt&type=Date" />
  </picture>
</a>

---

## Contributors

<!-- readme: collaborators,contributors -start -->
<table>
	<tbody>
		<tr>
            <td align="center">
                <a href="https://github.com/recepgunes1">
                    <img src="https://avatars.githubusercontent.com/u/28866347?v=4" width="100;" alt="recepgunes1"/>
                    <br />
                    <sub><b>Recep Gunes</b></sub>
                </a>
            </td>
            <td align="center">
                <a href="https://github.com/dogancanbakir">
                    <img src="https://avatars.githubusercontent.com/u/65292895?v=4" width="100;" alt="dogancanbakir"/>
                    <br />
                    <sub><b>Dogan Can Bakir</b></sub>
                </a>
            </td>
            <td align="center">
                <a href="https://github.com/omarkurt">
                    <img src="https://avatars.githubusercontent.com/u/1712468?v=4" width="100;" alt="omarkurt"/>
                    <br />
                    <sub><b>Omar Kurt</b></sub>
                </a>
            </td>
            <td align="center">
                <a href="https://github.com/ahsentekd">
                    <img src="https://avatars.githubusercontent.com/u/23294573?v=4" width="100;" alt="ahsentekd"/>
                    <br />
                    <sub><b>Ahsen</b></sub>
                </a>
            </td>
            <td align="center">
                <a href="https://github.com/atiilla">
                    <img src="https://avatars.githubusercontent.com/u/9992685?v=4" width="100;" alt="atiilla"/>
                    <br />
                    <sub><b>Atilla</b></sub>
                </a>
            </td>
            <td align="center">
                <a href="https://github.com/mirackayikci">
                    <img src="https://avatars.githubusercontent.com/u/134744464?v=4" width="100;" alt="mirackayikci"/>
                    <br />
                    <sub><b>mirackayikci</b></sub>
                </a>
            </td>
		</tr>
		<tr>
            <td align="center">
                <a href="https://github.com/numanturle">
                    <img src="https://avatars.githubusercontent.com/u/7007951?v=4" width="100;" alt="numanturle"/>
                    <br />
                    <sub><b>numan</b></sub>
                </a>
            </td>
		</tr>
	<tbody>
</table>
<!-- readme: collaborators,contributors -end -->

---

## Community

- 💬 **Discord**: [Join our community](https://discord.happyhacking.space)
- 🐛 **Issues**: [Report bugs](https://github.com/HappyHackingSpace/vt/issues)
- 🤝 **Contributing**: Check out [CONTRIBUTING.md](./CONTRIBUTING.md)

---

## License

This project is licensed under the MIT License - see the [LICENSE.md](./LICENSE.md) file for details.

---

<div align="center">

**Happy Hacking!** 🎯

</div>
