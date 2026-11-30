package launcher

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"strconv"
	"strings"
	"syscall"
)

// HelperArgs son los argumentos que recibe vpnway-exec.
type HelperArgs struct {
	EnvFile string
	Cwd     string
	Argv    []string
}

// ParseHelperArgs interpreta: [--env-file F] [--cwd D] -- cmd args...
func ParseHelperArgs(args []string) (HelperArgs, error) {
	var h HelperArgs
	for i := 0; i < len(args); i++ {
		switch a := args[i]; a {
		case "--":
			h.Argv = args[i+1:]
			if len(h.Argv) == 0 {
				return h, errors.New("falta el comando tras --")
			}
			return h, nil
		case "--env-file", "--cwd":
			if i+1 >= len(args) {
				return h, fmt.Errorf("%s necesita un valor", a)
			}
			if a == "--env-file" {
				h.EnvFile = args[i+1]
			} else {
				h.Cwd = args[i+1]
			}
			i++
		default:
			return h, fmt.Errorf("argumento desconocido %q", a)
		}
	}
	return h, errors.New("uso: vpnway-exec [--env-file F] [--cwd DIR] -- comando [args...]")
}

// TargetUID decide como qué usuario ejecutar: el que invocó pkexec (o sudo).
// Nunca se acepta un UID elegido libremente por el llamante.
func TargetUID(getenv func(string) string, realUID int) (int, error) {
	for _, k := range []string{"PKEXEC_UID", "SUDO_UID"} {
		if v := getenv(k); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				return 0, fmt.Errorf("%s inválido", k)
			}
			return n, nil
		}
	}
	return realUID, nil
}

// ReadEnvFile lee el fichero de entorno con comprobaciones de seguridad: debe
// ser un fichero normal (no enlace), del usuario destino y no legible por otros.
// Se borra tras leerlo.
func ReadEnvFile(path string, uid int) ([]string, error) {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("fichero de entorno: %w", err)
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		return nil, err
	}
	if st.Mode&syscall.S_IFMT != syscall.S_IFREG {
		return nil, errors.New("el fichero de entorno no es un fichero normal")
	}
	if int(st.Uid) != uid {
		return nil, errors.New("el fichero de entorno no pertenece al usuario")
	}
	if st.Mode&0o077 != 0 {
		return nil, errors.New("el fichero de entorno tiene permisos demasiado abiertos")
	}
	if st.Size > 1<<20 {
		return nil, errors.New("el fichero de entorno es demasiado grande")
	}
	b := make([]byte, st.Size)
	if _, err := io.ReadFull(f, b); err != nil {
		return nil, err
	}
	os.Remove(path)
	var env []string
	for _, e := range strings.Split(string(b), "\x00") {
		if strings.Contains(e, "=") {
			env = append(env, e)
		}
	}
	return env, nil
}

// UserInfo obtiene GID principal, grupos suplementarios y HOME de un UID.
func UserInfo(uid int) (gid int, groups []int, home string, err error) {
	u, err := user.LookupId(strconv.Itoa(uid))
	if err != nil {
		return 0, nil, "", err
	}
	gid, _ = strconv.Atoi(u.Gid)
	ids, _ := u.GroupIds()
	for _, g := range ids {
		if n, err := strconv.Atoi(g); err == nil {
			groups = append(groups, n)
		}
	}
	return gid, groups, u.HomeDir, nil
}

// DefaultEnv es el entorno mínimo si no se recibió fichero de entorno.
func DefaultEnv(uid int, home string) []string {
	u, _ := user.LookupId(strconv.Itoa(uid))
	name := ""
	if u != nil {
		name = u.Username
	}
	return []string{
		"HOME=" + home, "USER=" + name, "LOGNAME=" + name,
		"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin:/snap/bin",
		"XDG_RUNTIME_DIR=/run/user/" + strconv.Itoa(uid), EnvMarker,
	}
}
