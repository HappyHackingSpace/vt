<div align="center">

  <a href="https://vulnerabletarget.com">
    <img src="assets/banner.png" alt="Vulnerable Target movie poster: a knife cuts an onion whose rings are a target" width="100%">
  </a>

  <h1>vt</h1>

Spin up vulnerable targets from your terminal 🎯

[![Go Version](https://img.shields.io/github/go-mod/go-version/HappyHackingSpace/vt?style=flat-square)](https://go.dev/)
[![License](https://img.shields.io/github/license/HappyHackingSpace/vt?style=flat-square)](LICENSE.md)
[![Release](https://img.shields.io/github/v/release/HappyHackingSpace/vt?style=flat-square)](https://github.com/HappyHackingSpace/vt/releases)
[![Discord](https://img.shields.io/badge/Discord-Join-7289DA?style=flat-square&logo=discord&logoColor=white)](https://discord.happyhacking.space)

</div>

English · [Kurmancî](README.kmr.md)

`vt` starts vulnerable labs on your machine with Docker Compose: real CVEs, training apps and benchmarks. Use it to learn, to reproduce a CVE or to test a scanner. Browse the targets at [vulnerabletarget.com](https://vulnerabletarget.com).

> [!CAUTION]
> The labs are vulnerable on purpose. Run them on an isolated machine and never expose them to the internet. `vt` is in active development: read the [release notes](https://github.com/HappyHackingSpace/vt/releases) before you update.

## Install

You need Docker with Docker Compose. Install with Go 1.26 or later, or download a binary from the [releases page](https://github.com/HappyHackingSpace/vt/releases).

```bash
go install github.com/happyhackingspace/vt/cmd/vt@latest
```

## Quick start

```bash
vt ui                          # find, start and stop targets on one screen
vt list                        # find a target
vt inspect --id vt-juice-shop  # read its details and see if it runs
vt start --id vt-juice-shop    # start it and print its address
vt ps                          # see what runs and where it listens
vt logs --id vt-juice-shop     # read its last log lines
vt submit vt-xbow-022 --value 'FLAG{...}'  # check the flag you found
vt stop --id vt-juice-shop     # remove it and its data
```

The first run downloads the [templates](https://github.com/HappyHackingSpace/vt-templates) to `~/.local/share/vt/templates`, or to `$XDG_DATA_HOME/vt/templates` when that variable is set. An install that has `~/vt-templates` keeps it. `vt logs` and `vt inspect` without `--id` list the deployments and print the next command to type. Ports listen on `127.0.0.1` only. A lab that can reach your host, for example with a privileged container, starts with a warning. Once a day `vt list` and `vt start` check for a new vt release and new labs, and print a notice on stderr. Set `VT_NO_UPDATE_NOTIFIER=1` to turn the check off. The check does not run in CI or when stderr is not a terminal.

A lab whose `vt inspect` shows a goal hides a flag. vt gives each lab its flag as `FLAG`, for the build and in the compose file, and `vt submit` tells you whether yours is right. The flags come from a random key that vt makes on first use at `~/.local/state/vt/flag-key`, or under `$XDG_STATE_HOME/vt` when that variable is set: the same lab has the same flag on every start, and another one on every other machine. vt never prints a flag. Delete the key to get new flags; a running lab keeps its old flag, which `vt submit` then rejects, so stop and start it again (`vt stop` also deletes its data).

## Documentation

The full documentation is in the [wiki](https://github.com/HappyHackingSpace/vt/wiki).

| Page | Content |
|---|---|
| [Usage](https://github.com/HappyHackingSpace/vt/wiki/Usage) | All commands, flags, output and exit codes |
| [Templates](https://github.com/HappyHackingSpace/vt/wiki/Templates) | Catalog of the targets |
| [Playbooks](https://github.com/HappyHackingSpace/vt/wiki/Playbooks) | Start a group of targets with one command |
| [Template structure](https://github.com/HappyHackingSpace/vt/wiki/Template-Structure) | File format of a template |
| [Add a template](https://github.com/HappyHackingSpace/vt/wiki/Contributing) | Create and submit your own target |
| [Architecture](https://github.com/HappyHackingSpace/vt/wiki/Architecture) | How the code and the repositories fit together |

## Community

Ask on [Discord](https://discord.happyhacking.space), report bugs in the [issues](https://github.com/HappyHackingSpace/vt/issues), and read [CONTRIBUTING.md](CONTRIBUTING.md) before you change the code.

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

## License

[MIT](LICENSE.md)
