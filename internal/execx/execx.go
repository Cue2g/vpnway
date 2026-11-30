// Package execx abstrae la ejecución de comandos externos para que todo el
// código que toca el sistema (ip, nft, nmcli, systemctl...) sea testeable
// sustituyendo el Runner real por uno falso.
package execx

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Runner ejecuta un comando y devuelve su salida estándar.
type Runner interface {
	Run(name string, args ...string) (string, error)
	RunStdin(stdin, name string, args ...string) (string, error)
}

// CmdError describe un comando que falló, incluyendo su stderr.
type CmdError struct {
	Cmd    string
	Stderr string
	Err    error
}

func (e *CmdError) Error() string {
	msg := strings.TrimSpace(e.Stderr)
	if msg == "" {
		return fmt.Sprintf("%s: %v", e.Cmd, e.Err)
	}
	return fmt.Sprintf("%s: %v: %s", e.Cmd, e.Err, msg)
}

func (e *CmdError) Unwrap() error { return e.Err }

// OS ejecuta comandos reales del sistema operativo.
type OS struct {
	// Timeout por comando; 0 significa 30 segundos.
	Timeout time.Duration
}

// Run implementa Runner.
func (o OS) Run(name string, args ...string) (string, error) {
	return o.RunStdin("", name, args...)
}

// RunStdin implementa Runner.
func (o OS) RunStdin(stdin, name string, args ...string) (string, error) {
	t := o.Timeout
	if t == 0 {
		t = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), t)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		return out.String(), &CmdError{Cmd: Join(name, args...), Stderr: errb.String(), Err: err}
	}
	return out.String(), nil
}

// Join devuelve la línea de comando como texto (para logs y claves de Fake).
func Join(name string, args ...string) string {
	if len(args) == 0 {
		return name
	}
	return name + " " + strings.Join(args, " ")
}

// Call registra una invocación hecha a Fake.
type Call struct {
	Line  string
	Stdin string
}

// Response es la respuesta programada de Fake para un comando.
type Response struct {
	Out string
	Err error
}

// Fake es un Runner para tests: registra llamadas y devuelve respuestas
// programadas. Las claves de Responses son la línea completa (Join) o un
// prefijo terminado en "*".
type Fake struct {
	mu        sync.Mutex
	Calls     []Call
	Responses map[string]Response
	// Handler, si no es nil, tiene prioridad sobre Responses.
	Handler func(line, stdin string) (string, error, bool)
}

// NewFake crea un Fake vacío.
func NewFake() *Fake { return &Fake{Responses: map[string]Response{}} }

// On programa la respuesta para una línea (o prefijo con "*").
func (f *Fake) On(line, out string, err error) *Fake {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Responses == nil {
		f.Responses = map[string]Response{}
	}
	f.Responses[line] = Response{Out: out, Err: err}
	return f
}

// Run implementa Runner.
func (f *Fake) Run(name string, args ...string) (string, error) {
	return f.RunStdin("", name, args...)
}

// RunStdin implementa Runner.
func (f *Fake) RunStdin(stdin, name string, args ...string) (string, error) {
	line := Join(name, args...)
	f.mu.Lock()
	f.Calls = append(f.Calls, Call{Line: line, Stdin: stdin})
	h := f.Handler
	resp, ok := f.Responses[line]
	if !ok {
		best := ""
		for k, v := range f.Responses {
			if strings.HasSuffix(k, "*") {
				p := strings.TrimSuffix(k, "*")
				if strings.HasPrefix(line, p) && len(p) > len(best) {
					best, resp, ok = p, v, true
				}
			}
		}
	}
	f.mu.Unlock()
	if h != nil {
		if out, err, handled := h(line, stdin); handled {
			return out, err
		}
	}
	if ok {
		return resp.Out, resp.Err
	}
	return "", nil
}

// Lines devuelve las líneas de comando ejecutadas, en orden.
func (f *Fake) Lines() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.Calls))
	for i, c := range f.Calls {
		out[i] = c.Line
	}
	return out
}

// Reset borra las llamadas registradas.
func (f *Fake) Reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = nil
}
