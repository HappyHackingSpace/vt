<div align="center">

  <a href="https://vulnerabletarget.com">
    <img src="assets/banner.png" alt="Posterê fîlma Vulnerable Target: kêrek pîvazekê dibire ku xelekên wê armancek in" width="100%">
  </a>

  <h1>vt</h1>

Ji termînala xwe armancên qels veke 🎯

[![Go Version](https://img.shields.io/github/go-mod/go-version/HappyHackingSpace/vt?style=flat-square)](https://go.dev/)
[![License](https://img.shields.io/github/license/HappyHackingSpace/vt?style=flat-square)](LICENSE.md)
[![Release](https://img.shields.io/github/v/release/HappyHackingSpace/vt?style=flat-square)](https://github.com/HappyHackingSpace/vt/releases)
[![Discord](https://img.shields.io/badge/Discord-Join-7289DA?style=flat-square&logo=discord&logoColor=white)](https://discord.happyhacking.space)

</div>

[English](README.md) · Kurmancî

`vt` bi Docker Composeê labên qels li ser makîneya te dide destpêkirin: CVEyên rastîn, sepanên perwerdeyê û benchmark. Wê ji bo fêrbûnê, ji bo dubarekirina CVEyekê an ji bo testkirina scannerekê bi kar bîne. Li armancan li [vulnerabletarget.com](https://vulnerabletarget.com) binêre.

> [!CAUTION]
> Lab bi qestî qels in. Wan li ser makîneyeke îzolekirî bixebitîne û qet wan ji înternetê re vekirî nehêle. `vt` di pêşxistina çalak de ye: berî ku nû bikî [notên releaseê](https://github.com/HappyHackingSpace/vt/releases) bixwîne.

## Sazkirin

Docker bi Docker Compose pêwîst e. Bi Go 1.26 an nûtir saz bike, an binaryekê ji [rûpela releaseyan](https://github.com/HappyHackingSpace/vt/releases) dakêşe.

```bash
go install github.com/happyhackingspace/vt/cmd/vt@latest
```

## Destpêka bilez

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

Xebitandina yekem [şablonan](https://github.com/HappyHackingSpace/vt-templates) li `~/.local/share/vt/templates` dadixe, an jî dema ku ew guherbar diyar be li `$XDG_DATA_HOME/vt/templates`. Sazkirineke ku `~/vt-templates` hebe wê diparêze. `vt logs` û `vt inspect` bê `--id` bicîhkirinan rêz dikin û fermana din a ku divê were nivîsandin çap dikin. Port tenê li ser `127.0.0.1` guhdarî dikin. Labeke ku dikare bigihîje hosta te, mînak bi containereke îmtiyazdar, bi hişyariyekê dest pê dike. Rojê carekê `vt list` û `vt start` li releaseeke nû ya vt û labên nû kontrol dikin, û li stderr agahdariyekê çap dikin. Ji bo girtina kontrolê `VT_NO_UPDATE_NOTIFIER=1` diyar bike. Kontrol di CIyê de an dema stderr ne termînal be naxebite.

Labeke ku `vt inspect` jê re armancekê nîşan dide alayekê (flag) vedişêre. vt alaya her labê wekî `FLAG` dide wê, ji bo buildê û di pela compose de, û `vt submit` ji te re dibêje ka ya te rast e an na. Al ji mifteyeke rasthatî tên ku vt di bikaranîna yekem de li `~/.local/state/vt/flag-key` çêdike, an jî dema ku ew guherbar diyar be di bin `$XDG_STATE_HOME/vt` de: heman lab di her destpêkirinê de heman alayê digire, û li ser her makîneyeke din alayeke din. vt tu carî alayekê çap nake. Ji bo alayên nû mifteyê jê bibe; labeke ku dixebite alaya xwe ya kevn diparêze, ku `vt submit` paşê red dike, ji ber vê yekê wê rawestîne û dîsa dest pê bike (`vt stop` daneyên wê jî jê dibe).

## Belge

Belgeyên tevahî di [wiki](https://github.com/HappyHackingSpace/vt/wiki)yê de ne.

| Rûpel | Naverok |
|---|---|
| [Bikaranîn](https://github.com/HappyHackingSpace/vt/wiki/Usage) | Hemû ferman, flag, derketin û kodên derketinê |
| [Şablon](https://github.com/HappyHackingSpace/vt/wiki/Templates) | Kataloga armancan |
| [Playbook](https://github.com/HappyHackingSpace/vt/wiki/Playbooks) | Komeke armancan bi fermanekê bide destpêkirin |
| [Avahiya şablonê](https://github.com/HappyHackingSpace/vt/wiki/Template-Structure) | Formata pelê ya şablonekê |
| [Şablonekê lê zêde bike](https://github.com/HappyHackingSpace/vt/wiki/Contributing) | Armanca xwe biafirîne û bişîne |
| [Mîmarî](https://github.com/HappyHackingSpace/vt/wiki/Architecture) | Kod û depo çawa li hev tên |

## Civak

Li [Discord](https://discord.happyhacking.space)ê bipirse, bugan di [issueyan](https://github.com/HappyHackingSpace/vt/issues) de ragihîne, û berî ku kodê biguherînî [CONTRIBUTING.md](CONTRIBUTING.md) bixwîne.

## Beşdar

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

## Lîsans

[MIT](LICENSE.md)
