#!/bin/sh
# Comprueba el .deb ya construido: contenido, permisos, metadatos y librerías.
set -eu
deb="$1"
fail() { echo "✘ check-deb: $*" >&2; exit 1; }

dpkg-deb --info "$deb" >/dev/null || fail "metadatos ilegibles"
list=$(dpkg-deb --contents "$deb")
for f in ./usr/bin/vpnway ./usr/libexec/vpnway/vpnway-exec \
         ./usr/lib/systemd/system/vpnway.service \
         ./usr/lib/NetworkManager/dispatcher.d/90-vpnway \
         ./usr/share/polkit-1/actions/org.vpnway.policy \
         ./usr/share/applications/vpnway.desktop \
         ./usr/share/icons/hicolor/scalable/apps/vpnway.svg \
         ./etc/vpnway/config.json ./usr/share/doc/vpnway/README.md \
         ./usr/share/doc/vpnway/README.es.md ./usr/share/doc/vpnway/LICENSE; do
    echo "$list" | grep -q " $f\$" || fail "falta $f"
done
echo "$list" | grep " ./usr/bin/vpnway$" | grep -q '^-rwxr-xr-x root/root' || fail "permisos de vpnway"
echo "$list" | grep " ./usr/libexec/vpnway/vpnway-exec$" | grep -q '^-rwxr-xr-x root/root' || fail "permisos del helper (no debe ser setuid)"
echo "$list" | grep " ./usr/lib/NetworkManager/dispatcher.d/90-vpnway$" | grep -q '^-rwxr-xr-x root/root' || fail "permisos del dispatcher"

# Todas las librerías dinámicas del binario deben venir de paquetes en Depends.
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
dpkg-deb -x "$deb" "$tmp"
file "$tmp/usr/libexec/vpnway/vpnway-exec" | grep -q "statically linked" || fail "el helper debe ser estático"
depends=$(dpkg-deb -f "$deb" Depends)
# Solo dependencias DIRECTAS (NEEDED); las transitivas las declaran sus propios paquetes.
for soname in $(readelf -d "$tmp/usr/bin/vpnway" | sed -n 's/.*Shared library: \[\(.*\)\]/\1/p'); do
    lib=$(ldconfig -p | awk -v s="$soname" '$1 == s && /x86-64/ {print $NF; exit}')
    [ -n "$lib" ] || fail "no se encuentra $soname en el sistema"
    pkg=$(dpkg -S "$(readlink -f "$lib")" 2>/dev/null | head -1 | cut -d: -f1) || true
    case "$pkg" in
        ""|libc6|libgcc-s1|libstdc++6) continue ;;
    esac
    echo "$depends" | grep -q "$pkg" || fail "la librería $soname ($pkg) no está en Depends"
done
# Librerías que GLFW carga con dlopen en tiempo de ejecución (no salen en NEEDED).
for pkg in libx11-6 libxcursor1 libxrandr2 libxinerama1 libxi6 libxxf86vm1 libxkbcommon0 libwayland-cursor0 libwayland-egl1; do
    echo "$depends" | grep -q "$pkg" || fail "$pkg (cargada por GLFW con dlopen) debe estar en Depends"
done
echo "✔ check-deb: contenido, permisos y dependencias correctos"
