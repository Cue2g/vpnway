# vpnway

**Split tunneling por aplicación en Linux.** Elige qué aplicaciones salen por tu
VPN de NetworkManager y cuáles por tu conexión normal — se acabó el todo o nada.

[🇬🇧 English](README.md)

![Go 1.26](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)
![Plataforma Linux](https://img.shields.io/badge/platform-Linux-FCC624?logo=linux&logoColor=black)
![Licencia MIT](https://img.shields.io/badge/license-MIT-green)
![GUI Fyne](https://img.shields.io/badge/GUI-Fyne-5B4B8A)
![Versión 1.0.0](https://img.shields.io/badge/version-1.0.0-blue)

> **Estado:** versión 1.0.0. Desarrollado y probado en Ubuntu 26.04 (amd64).

---

## Índice

- [Por qué vpnway](#por-qué-vpnway)
- [Capturas](#capturas)
- [Características](#características)
- [Los dos modos](#los-dos-modos)
- [Cómo funciona](#cómo-funciona)
- [Instalación](#instalación)
- [Inicio rápido](#inicio-rápido)
- [Referencia de la CLI](#referencia-de-la-cli)
- [Compatibilidad de VPN](#compatibilidad-de-vpn)
- [Configuración](#configuración)
- [Seguridad](#seguridad)
- [Estructura del proyecto](#estructura-del-proyecto)
- [Compilar desde el código](#compilar-desde-el-código)
- [Pruebas](#pruebas)
- [Resolución de problemas](#resolución-de-problemas)
- [Limitaciones](#limitaciones)
- [Contribuir](#contribuir)
- [Licencia](#licencia)

---

## Por qué vpnway

Una VPN suele ser todo o nada: o todo tu ordenador sale por el túnel, o nada.
Eso es un problema cuando solo quieres la VPN para algunas cosas:

- Ver contenido de otro país **en el navegador por la VPN**, mientras Spotify y
  los juegos van por tu **conexión normal** (más rápida).
- Tenerlo todo protegido por la VPN **menos la app del banco**, que no te deja
  entrar si te detecta en el extranjero.
- Mandar solo una herramienta de terminal (`curl`, `git`, un descargador) por el
  túnel sin ralentizar el resto del escritorio.

vpnway pone cada aplicación detrás de la salida de red que tú elijas. Funciona
sobre una VPN de NetworkManager (OpenVPN, WireGuard…) sin cambiar cómo está
configurado NetworkManager.

## Capturas

| Modo `vpn-only` | Modo `direct-except` |
|---|---|
| ![vpnway en modo vpn-only](screenshots/vpn.png) | ![vpnway en modo direct-except](screenshots/direct.png) |

| Kill switch activo | Servicio apagado |
|---|---|
| ![Apps seleccionadas bloqueadas porque la VPN está caída](screenshots/blocked.png) | ![vpnway con el servicio apagado](screenshots/off.png) |

| Añadir una aplicación |
|---|
| ![Ventana para añadir una aplicación](screenshots/add.png) |

## Características

- **Dos modos** — `vpn-only` (solo las apps elegidas usan la VPN) y
  `direct-except` (todo usa la VPN salvo las apps elegidas).
- **Por aplicación, heredado por los hijos** — la selección es un network
  namespace, así que todos los procesos que lanza una app siguen el mismo camino.
- **Compatible con snap y flatpak** — incluido el snap de Firefox.
- **Kill switch real** — si la salida elegida cae, esas apps se quedan sin red en
  lugar de usar la otra ruta sin avisar.
- **Perfiles de navegador aislados** — tu navegador normal y el de la VPN pueden
  estar abiertos a la vez.
- **CLI y GUI** — interfaz de línea de comandos completa y ventana de escritorio
  Fyne.
- **No toca NetworkManager** — sin plugins ni cambios en los perfiles. Al
  desinstalar, la red queda exactamente como estaba.
- **Sin fugas por IPv6** — IPv6 está desactivado dentro del namespace.
- **DNS que sigue a la app** — un pequeño proxy DNS dentro del namespace mantiene
  la resolución para las apps que ignoran systemd-resolved (p. ej. Firefox snap).
- **Sin huecos al recargar** — las reglas de enrutado se intercambian de forma
  atómica entre dos juegos alternos.
- **Diagnóstico integrado** — `vpnway doctor` y `vpnway check` muestran qué falla
  y si el tráfico va de verdad por donde debería.

## Los dos modos

| Modo | Resto del sistema | Apps de vpnway | Uso típico |
|---|---|---|---|
| `vpn-only` | Directo (LAN) | **VPN** | Usar la VPN para una o dos apps sin ralentizar el resto. |
| `direct-except` | VPN | **Directo (LAN)** | Estar protegido por defecto, con excepciones (banco, juegos, streaming). |

Valores por defecto: `vpn-only`, kill switch **activado**, acceso a la LAN
**activado**. Puedes cambiar de modo cuando quieras; cambiar ajustes pide
autenticación de administrador.

## Cómo funciona

vpnway ejecuta las aplicaciones elegidas dentro de un **network namespace**
dedicado. El namespace tiene un único enlace virtual con el host, y el enrutado
por políticas del host decide si ese enlace sale por la VPN o por la conexión
normal.

```
┌──────────────── sesión de usuario ───────────┐      ┌──────────────── root (systemd) ────────────────┐
│ vpnway CLI / GUI                             │      │ vpnway daemon                                  │
│  ├─ escribe el entorno en $XDG_RUNTIME_DIR   │      │  ├─ netinfo: ip / nmcli                        │
│  └─ pkexec vpnway-exec ──────────────────────┼─────▶│  ├─ netns: namespace + veth                    │
│                                              │      │  ├─ rules: ip rule/route + nftables            │
│ vpnway-exec (root → setns → setuid)          │      │  ├─ DNS proxy 127.0.0.53 (dentro del namespace)│
│  └─ execve(app) dentro del namespace         │      │  └─ /run/vpnway/status.json                    │
└──────────────────────────────────────────────┘      └────────────────────────────────────────────────┘
```

Dentro del namespace solo hay `lo`, `vw-ns` (`10.153.0.2`) y una ruta por defecto
vía `10.153.0.1`. En el lado del host, `vw-host` (`10.153.0.1`) es por donde sale
el tráfico, y `ip rule` lo manda a la interfaz de la VPN o a la de la LAN según el
modo.

`10.153.0.1` y `10.153.0.2` son direcciones privadas punto a punto
(`10.153.0.0/30`) del enlace virtual entre el host y el namespace. No son tu IP
pública: nunca salen del equipo, y la dirección que ve un servidor remoto es
siempre la de la VPN o la de tu operador.

### ¿Por qué un network namespace?

La primera opción que se evaluó fue marcar paquetes por **cgroup v2** con
nftables. Se descartó tras medirlo en una máquina real:

- Los **snaps** (Firefox en Ubuntu) se mueven solos a su propio scope transitorio.
- Chromium, Brave y Spotify crean su propio scope, pero dejan procesos auxiliares
  (por ejemplo el *NetworkService*) en el scope del lanzador.
- El cgroup de un socket queda fijado **al crearlo**, así que mover procesos
  después no basta.

Un network namespace no tiene ninguno de esos problemas: lo heredan todos los
descendientes, y ni `snap-confine`, ni `bwrap` (flatpak con `--share=network`), ni
los cambios de cgroup pueden sacar un proceso de él.

### Procesos

| Proceso | Quién lo lanza | Privilegios | Misión |
|---|---|---|---|
| `vpnway daemon` | systemd (`vpnway.service`) | root, con capacidades acotadas | Mantiene el namespace, el enrutado, el NAT y el DNS al día. |
| `vpnway-exec` | `pkexec`, desde la CLI o la GUI | root al principio; luego baja a tu usuario | Entra en el namespace y ejecuta la app. |
| `vpnway` (CLI/GUI) | Tú | Tu usuario | Configura, lanza apps y muestra el estado. Nunca escribe en `/etc` directamente: pide permisos con `pkexec`. |

### Enrutado y kill switch

- El demonio detecta la VPN activa y la salida directa (LAN) desde `ip route` y
  `nmcli` en cada pasada (cada 2 segundos).
- Se usan dos juegos alternos de prioridades de reglas y tablas de rutas. `Apply`
  rellena el juego **inactivo**, lo activa y solo después borra el anterior. Si
  algún paso falla, se deshace el juego nuevo y el anterior queda intacto: nunca
  hay un instante sin reglas.
- La ruta por defecto del namespace es `unreachable` cuando la salida elegida no
  está disponible y el kill switch está activado. Las apps elegidas se quedan sin
  red; no caen a la otra ruta.
- El tráfico saliente del namespace se enmascara con nftables. Si Docker o ufw
  dejaron la cadena `FORWARD` en `DROP`, vpnway inserta las reglas de aceptación
  mínimas e idempotentes y las retira al parar.

### DNS

- Las apps con glibc + `nss-resolve` llegan a systemd-resolved por su socket.
- Las apps que leen `/etc/resolv.conf` directamente (en especial el snap de
  Firefox, que trae su propio `nsswitch`) encuentran el proxy DNS de vpnway en
  `127.0.0.53` dentro del namespace, que reenvía al resolutor real del sistema.
- En `vpn-only`, las consultas a los DNS de la VPN se fijan al túnel. Para la
  salvedad de `direct-except`, ver [Limitaciones](#limitaciones).

## Instalación

### Requisitos

- **Ubuntu 26.04 (amd64)** — el `.deb` está compilado y probado para este
  objetivo.
- **NetworkManager** con una conexión VPN activa (OpenVPN, WireGuard…).
- `systemd`, `iproute2`, `nftables`, `polkit`/`pkexec` (declarados como
  dependencias del paquete).
- Una sesión de escritorio para la GUI (la CLI y el servicio funcionan sin ella).

### Instalar el paquete

Descarga el `.deb` desde [GitHub Releases](https://github.com/Cue2g/vpnway/releases/latest):

```sh
sudo apt install ./vpnway_1.0.0_amd64.deb
```

Si lo has compilado en local, el fichero está en `build/`:

```sh
sudo apt install ./build/vpnway_1.0.0_amd64.deb
```

El servicio se habilita y arranca solo, también tras reiniciar. Abre **vpnway**
desde el menú de aplicaciones o ejecuta `vpnway gui`.

Comprueba la instalación con:

```sh
vpnway doctor
vpnway status
```

### Desinstalar

```sh
sudo apt remove vpnway
```

Quitar el paquete para el servicio, retira las reglas de enrutado, el NAT, el par
veth y el namespace, y deja NetworkManager exactamente como estaba. `apt purge`
borra además `/etc/vpnway`, `/var/lib/vpnway` y `/run/vpnway`.

## Inicio rápido

### GUI

1. Conecta tu VPN como siempre (por ejemplo desde NetworkManager).
2. Abre **vpnway**.
3. Mira el escudo de estado de arriba:
   - 🟢 **Apps protegidas** — tus apps elegidas salen por la VPN.
   - 🟠 **Apps en directo** — tus apps elegidas salen sin VPN (`direct-except`).
   - 🔴 **Apps bloqueadas** — la VPN se ha caído y esas apps se quedan sin
     Internet (kill switch funcionando).
   - ⚪ **Servicio apagado** — pulsa **Encender servicio**.
4. Elige el modo pulsando una de las dos tarjetas grandes.
5. Pulsa **Añadir app** y elige de la lista (Brave, Firefox, Spotify…).
6. Pulsa **Abrir** en la fila de la app dentro del mapa de conexiones, o usa su
   entrada de menú **"(vía vpnway)"**. El mapa muestra los dos carriles de salida
   (VPN y directa), el resto del equipo y qué apps están activas; pasa el ratón
   por una fila para resaltar su enlace y pulsa el nodo de VPN o Internet para ver
   los detalles.
7. Pulsa **Comprobar IP** para comparar tu IP normal con la que ven las webs desde
   vpnway.

Algunas apps son de instancia única (Spotify, Discord, VS Code…): ciérralas antes
de abrirlas por vpnway, o se reutilizará la ventana que ya tengas abierta. Los
navegadores conocidos son la excepción: vpnway les da un perfil aparte, así que
pueden convivir los dos.

### CLI

```sh
vpnway status                     # estado del servicio y de las apps
vpnway add --desktop brave-browser
vpnway run --app brave-browser    # o: vpnway run -- curl ifconfig.me
vpnway mode direct-except         # cambia el modo (pide autenticación)
vpnway check                      # compara tu IP normal y la de vpnway
vpnway doctor                     # diagnóstico de la instalación
```

## Referencia de la CLI

| Comando | Qué hace | Privilegios |
|---|---|---|
| `vpnway gui` | Abre la ventana. | Usuario |
| `vpnway status [--json]` | Estado del servicio, datos de la VPN y apps activas. `--json` imprime todo en JSON. | Usuario |
| `vpnway run [--no-isolate] -- CMD` | Lanza `CMD` dentro del namespace. | Usuario (pide `pkexec`) |
| `vpnway run [--no-isolate] [--detach] --app ID [-- extra]` | Lanza una app guardada. | Usuario (pide `pkexec`) |
| `vpnway apps` (alias `list`) | Lista tus apps guardadas. | Usuario |
| `vpnway installed` | Lista las apps instaladas (`.desktop`) que puedes añadir. | Usuario |
| `vpnway add --desktop ID` | Añade una app instalada y crea su lanzador en el menú. | Usuario |
| `vpnway add [--name N] [--no-isolate] [--no-launcher] -- CMD` | Añade un comando. | Usuario |
| `vpnway remove ID` (alias `rm`) | Quita una app y su lanzador. | Usuario |
| `vpnway mode [vpn-only\|direct-except]` | Muestra o cambia el modo. | Cambiar: `pkexec` |
| `vpnway set kill-switch\|lan on\|off` | Cambia el kill switch o el acceso a la LAN. | Cambiar: `pkexec` |
| `vpnway vpn [NOMBRE\|auto]` | Muestra o fija la conexión VPN a usar. | Cambiar: `pkexec` |
| `vpnway ip` | IP pública vista desde fuera del namespace. | Usuario |
| `vpnway check` | Compara la IP directa con la IP dentro del namespace. | Usuario |
| `vpnway doctor` | Comprueba herramientas, helper, polkit, servicio y reglas. | Usuario |
| `vpnway apply` / `vpnway off` | Reinicia / detiene el servicio. | `pkexec` si no eres root |
| `vpnway version` | Versión. | Usuario |
| `vpnway daemon` | Modo servicio; lo usa systemd. | root |
| `vpnway teardown` | Retira reglas, NAT, veth y namespace (lo usa `prerm`). | root |

Códigos de salida:

| Código | Significado |
|---|---|
| `0` | Correcto. |
| `1` | Error (configuración, servicio no listo, fallo al lanzar…). |
| `2` | Argumentos mal escritos (lo imprime el paquete `flag`). |
| `3` | `status`: el servicio está parado. |
| otro | `run`: código de salida de la aplicación lanzada. |

Notas:

- `run` comprueba antes que el servicio está vivo (estado publicado hace menos de
  15 s y reglas aplicadas). Si no, falla sin lanzar nada.
- `run` avisa si el programa ya está corriendo fuera del namespace.
- `mode`, `set` y `vpn` piden permisos con `pkexec`, guardan
  `/etc/vpnway/config.json` y envían `systemctl reload` al servicio.

## Compatibilidad de VPN

La detección lee las rutas IPv4/IPv6 de la tabla `main` y las conexiones activas
de NetworkManager. Si `vpn` está fijado en la configuración, solo se considera esa
conexión; si no, se usa la primera conexión activa de tipo `vpn` o `wireguard`.

| Tipo de VPN | Cómo se detecta | Estado |
|---|---|---|
| OpenVPN gestionada por NetworkManager (p. ej. TunnelBear, `tun0`) | Tipo `vpn` en NM + interfaz `tun*` | **Probado en vivo.** |
| WireGuard gestionada por NetworkManager | Tipo `wireguard` en NM | **Probado en vivo.** |
| OpenVPN o `wg-quick` lanzados a mano, fuera de NM | Ruta por defecto en `tun*`/`wg*` | **Probado en vivo.** |
| Cualquier VPN de NM cuyo dispositivo empiece por `tun`, `tap`, `wg`, `ppp`, `ipsec`, `vti`, `proton`, `nordlynx` o `mullvad` | Como arriba | Depende del prefijo y de cómo exponga NetworkManager la conexión. |
| VPN con un nombre de interfaz distinto (`tailscale0`, `cscotun0`, `CloudflareWARP`, `gpd0`…) | No encaja en el patrón de túneles | **No detectada** salvo que NM la reporte como `vpn`/`wireguard`; aun así, la resolución de la interfaz por rutas puede fallar. |
| VPN que usa sus propias tablas de enrutado o policy routing (p. ej. Tailscale con exit node) | La ruta por defecto no está en `main` | **No detectada** (por diseño, las rutas se leen de `main`). |
| VPN con su propio firewall que bloquea `vw-host` | nftables/iptables externos | Puede bloquear el tráfico; no evaluado. |
| Varias VPN a la vez | Solo se usa una | La primera, o la fijada en `vpn`. Las demás quedan fuera. |
| "VPN" de navegador o extensión (proxy HTTP/SOCKS) | No es una VPN de red | **No aplica**: vpnway trabaja a nivel de red del sistema. |
| Servidores sin NetworkManager (netplan/networkd puros) | Sin conexiones activas de NM | **No soportado** por la detección de NM; solo puede funcionar el camino manual con `tun*`. |

**Resumen:** OpenVPN y WireGuard gestionados por NetworkManager son los casos
pensados. Otras VPN funcionan si crean una interfaz `tun*`/`wg*`/… y ponen su ruta
por defecto en la tabla `main`. Para cualquier otra, hay que probarlo.

## Configuración

### `/etc/vpnway/config.json` (global, conffile)

```json
{
  "mode": "vpn-only",
  "kill_switch": true,
  "allow_lan": true
}
```

| Campo | Tipo | Por defecto | Significado |
|---|---|---|---|
| `mode` | `"vpn-only"` o `"direct-except"` | `vpn-only` | Modo de enrutado. Cualquier otro valor es un error de validación. |
| `vpn` | texto, opcional | vacío (auto) | Nombre o UUID de la conexión de NetworkManager. Vacío = la VPN activa. |
| `kill_switch` | booleano | `true` | Si la salida elegida cae, las apps se quedan sin red. |
| `allow_lan` | booleano | `true` | Las apps de vpnway ven la red local (impresora, NAS…). |

Si el fichero no existe, se usan los valores por defecto. Si está corrupto, el
servicio conserva el error en el estado y usa los valores por defecto. La
escritura es atómica (fichero temporal + `rename`, `0644`).

### `~/.config/vpnway/apps.json` (por usuario)

```json
{
  "apps": [
    {
      "id": "brave-browser",
      "name": "Brave",
      "exec": "/usr/bin/brave-browser-stable %U",
      "icon": "brave-browser",
      "desktop": "brave-browser",
      "isolate": true
    }
  ]
}
```

| Campo | Significado |
|---|---|
| `id` | Identificador único (slug del nombre o el ID del `.desktop`). |
| `name` | Nombre visible. |
| `exec` | Línea de comando, sin los códigos `%u`, `%f`… |
| `icon` | Nombre de icono, si lo tiene. |
| `desktop` | ID del `.desktop` de origen, si se añadió desde el menú. |
| `isolate` | Usar un perfil separado (solo navegadores). |

## Seguridad

vpnway necesita root para crear namespaces y cambiar el enrutado, pero mantiene la
superficie privilegiada lo más pequeña posible.

| Acción polkit | Ejecutable | Política |
|---|---|---|
| `org.vpnway.exec` | `/usr/libexec/vpnway/vpnway-exec` | `allow_active=yes`, el resto `no` |
| `org.vpnway.admin` | `/usr/bin/vpnway` | `auth_admin_keep` (activo), `auth_admin` (resto) |

Lo que garantiza el helper de lanzamiento:

- **Usuario fijado por el sistema** — toma el UID de `PKEXEC_UID` o `SUDO_UID`;
  nunca lo acepta como argumento.
- **Fichero de entorno seguro** — se abre con `O_NOFOLLOW`; debe ser un fichero
  normal, del usuario destino, sin permisos para otros y de 1 MiB como máximo. Se
  borra tras leerlo, así que no se puede usar el helper para leer ficheros ajenos
  (por ejemplo, un enlace simbólico a `/etc/shadow`).
- **Sin secretos en la línea de comandos** — el entorno viaja en un fichero, no en
  `argv`, que sería visible en `ps`.
- **Bajada de privilegios** — `setns` en un hilo bloqueado, luego `setgroups`,
  `setgid` y `setuid` al usuario. Después comprueba que ya no puede volver a root
  y hace `execve`.
- **No es setuid** — `vpnway-exec` no tiene el bit SUID; solo lo ejecuta `pkexec`.

El servicio usa `NoNewPrivileges=yes` y un `CapabilityBoundingSet` restringido
(`CAP_NET_ADMIN`, `CAP_NET_RAW`, `CAP_NET_BIND_SERVICE`, `CAP_SYS_ADMIN`,
`CAP_SYS_PTRACE`, `CAP_DAC_OVERRIDE`, `CAP_KILL`). A propósito no usa
`ProtectSystem`, `PrivateTmp` ni similares, porque crean un namespace de montaje
privado que ocultaría `/run/netns/vpnway` al resto del sistema.

## Estructura del proyecto

```
cmd/vpnway/          punto de entrada de la CLI, la GUI y el daemon
cmd/vpnway-exec/     helper privilegiado (estático, no setuid)
internal/cli/        subcomandos y ayuda
internal/config/     modos, /etc/vpnway/config.json, apps.json
internal/daemon/     bucle detectar → aplicar → publicar
internal/netinfo/    detección de VPN, gateway, DNS y salida directa
internal/netns/      creación del namespace y del veth
internal/rules/      planes de ip rule/route y nftables (constructor puro + aplicación)
internal/nsenter/    las únicas llamadas a setns(2) y el exec final
internal/dnsproxy/   proxy DNS dentro del namespace
internal/gui/        ventana Fyne; la lógica vive en gui/vm (sin Fyne)
packaging/           árbol del .deb, unidad systemd, política polkit, dispatcher de NM
scripts/             verificación del paquete
itest/               pruebas de integración reales (build tag `integration`)
```

La regla de dependencias es sencilla: los paquetes de bajo nivel no conocen a los
de alto nivel, y `wiring` es el único que conecta todo con el sistema real.
`execx.Runner` es la costura que permite simular comandos en los tests.

## Compilar desde el código

Requisitos: Go ≥ 1.26, `gcc`, `libgl1-mesa-dev` y `libxxf86vm-dev`.

```sh
sudo apt install golang gcc libgl1-mesa-dev libxxf86vm-dev
make test
make deb
sudo apt install ./build/vpnway_1.0.0_amd64.deb
```

`make deb` ejecuta antes toda la batería de tests: si algo falla, no se compila el
paquete. Después compila `bin/vpnway` (CLI/GUI/daemon, cgo + Fyne) y
`bin/vpnway-exec` (helper estático, `CGO_ENABLED=0`), empaqueta el `.deb` y
ejecuta `scripts/check-deb.sh` sobre el resultado.

| Objetivo | Qué hace |
|---|---|
| `make test` | Comprueba formato, `go vet` y todos los tests. Obligatorio antes de compilar. |
| `make build` | `test` + binarios en `bin/`. |
| `make deb` | `test` + `build` + `.deb` + comprobación del paquete. |
| `make install` | Instala el `.deb` con `apt` (pide sudo). |
| `make itest` | Pruebas de integración reales (requieren root, VPN activa y el paquete instalado). |
| `make cover` | Informe de cobertura en `build/cover.html`. |
| `make icon` | Regenera el icono SVG. |
| `make clean` | Borra `bin/` y `build/`. |

## Pruebas

La norma del proyecto es: **nada se compila ni se empaqueta sin pasar todos los
tests.**

| Nivel | Qué cubre | Cómo |
|---|---|---|
| Unitarias | Todos los paquetes. Toda interacción con el sistema pasa por `execx.Runner` o rutas inyectables. Fixtures reales (`ip -j route`, `nmcli`, `.desktop` de Brave y del snap de Firefox). Planes de enrutado con ficheros *golden* en `internal/rules/testdata`. Intercambio de juegos A/B, *rollback* e idempotencia. Seguridad del fichero de entorno (symlink, dueño, permisos, tamaño). Proxy DNS UDP/TCP de extremo a extremo. GUI con el driver de test de Fyne (sin pantalla). | `make test` |
| Empaquetado | Campos de `control`, XML de polkit, unidad systemd (`systemd-analyze`), `.desktop`, sintaxis (`sh -n`) y permisos de scripts, comportamiento real del dispatcher con un `systemctl` falso, icono = `gui.AppIconSVG`. | `make test` (`./packaging`) |
| Paquete | Contenido y permisos del `.deb`, helper estático, cada librería enlazada viene de un paquete listado en `Depends`. | `scripts/check-deb.sh` (dentro de `make deb`) |
| Integración | Servicio vivo con VPN, IP pública real en ambos modos, DNS UDP/TCP dentro del namespace, el helper ejecuta como el usuario dentro del namespace, ruta de kill switch instalada, sin reglas ni tabla nft al parar. Prueba opcional de kill switch en vivo (`VPNWAY_ITEST_KILLSWITCH=1`). | `make itest` |

La cobertura de `internal/` está entre el 93 % y el 100 % en casi todos los
paquetes. Las excepciones son `nsenter` y `wiring`, cuyas rutas de root se cubren
con las pruebas de integración.

## Resolución de problemas

| Síntoma | Comprobación |
|---|---|
| "servicio apagado" | `systemctl status vpnway`, `journalctl -u vpnway -e` |
| `vpnway status` dice APAGADO pero el servicio está activo | El estado tiene más de 15 s. Mira `journalctl -u vpnway -e`. |
| Una app sale por la ruta equivocada | ¿Ya estaba abierta fuera del namespace? Ciérrala. Comprueba que aparece en "Apps en vpnway" en `vpnway status`. |
| Sin DNS dentro | `sudo ip netns exec vpnway getent hosts example.com`; mira el contador de consultas en `vpnway status`. |
| Sin red dentro con la VPN conectada | `ip rule`, `ip route show table 5151`, `sudo nft list table ip vpnway`, `sudo iptables -S FORWARD`. |
| Sin red dentro con la VPN caída | Es el kill switch haciendo su trabajo. |
| VPN no detectada | `vpnway doctor`; `nmcli -t -f NAME,UUID,TYPE,DEVICE con show --active`; `ip -j route show table main`. Compara con [Compatibilidad de VPN](#compatibilidad-de-vpn). |
| `pkexec` pide contraseña al abrir apps | Falta un agente polkit en la sesión, o la sesión no es "activa" (p. ej. por SSH). |
| `doctor` avisa de que falta el helper | Reinstala el paquete: falta `/usr/libexec/vpnway/vpnway-exec`. |
| Diagnóstico general | `vpnway doctor` |

## Al cerrar la ventana

Si hay algo corriendo dentro de vpnway al cerrar la ventana, se muestra la lista
de programas y se pide confirmación. Si aceptas, los cierra todos (SIGTERM y, a
los 5 segundos, SIGKILL) y sale; si cancelas, no cambia nada. Incluye lo lanzado
con `vpnway run`. El servicio del sistema sigue en marcha.

## Limitaciones

- **Detección de VPN**: solo ve VPN de NetworkManager, o interfaces de túnel con
  un nombre conocido, y solo la ruta por defecto de la tabla `main`.
- **Una VPN a la vez.**
- **Apps de instancia única** (Spotify, Discord, VS Code…): reutilizan la
  instancia que ya esté abierta. Ciérrala antes de abrirla por vpnway; la GUI y la
  CLI lo avisan. Los navegadores conocidos se aíslan con su propio perfil.
- Desde el namespace no se llega a servicios del sistema que escuchan solo en
  `127.0.0.1`, porque el loopback del namespace es otro.
- En `direct-except`, el DNS de las apps directas sigue pasando por el resolutor
  del sistema (el de la VPN). La conexión sale directa, pero algunas CDN pueden
  devolver servidores del país de la VPN.
- IPv6 está desactivado dentro del namespace (por diseño). Las apps de vpnway no
  usan IPv6.
- Abrir una app desde el menú normal no la mete en vpnway: usa el lanzador
  "(vía vpnway)", la GUI o `vpnway run`.
- **Se requiere NetworkManager.** Sin él, la detección de VPN no funciona.
- Las apps con sandbox propio (flatpak, snap) funcionan, pero según su
  configuración de red pueden no respetar el namespace. Se han probado Firefox
  snap y Brave.
- El paquete solo se compila para **Ubuntu 26.04 amd64**.

## Contribuir

Las issues y los pull requests son bienvenidos. Antes de enviar un cambio:

```sh
make test
```

Mantén el estilo existente (biblioteca estándar cuando sea posible, interacción
con el sistema detrás de `execx.Runner`, lógica de enrutado en funciones puras,
lógica de la GUI en `gui/vm`). Si tocas el empaquetado, ejecuta también
`make deb`: valida el contenido y las dependencias del `.deb`.

Al contribuir aceptas que tus cambios se publican bajo la licencia del proyecto.

## Licencia

[MIT](LICENSE) © 2026 Gustavo Blanco
