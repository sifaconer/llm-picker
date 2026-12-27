// llm: a small Ollama-style front end for the llama.app router.
//
// The heavy lifting (spawning llama-server children, swapping models,
// the OpenAI-compatible API) is done by `llama service` in router mode.
// This tool only keeps the presets file, starts the service with the
// right flags and offers a picker so nobody has to remember commands.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

var (
	home       = os.Getenv("HOME")
	presetPath = envOr("LLM_PRESETS", filepath.Join(home, ".config/llm/models.ini"))
	llamaBin   = envOr("LLM_LLAMA", findLlama())
	port       = envOr("LLM_PORT", "9931")
	baseURL    = "http://localhost:" + port
	serviceLog = filepath.Join(home, ".config/llama.cpp/service.log")
)

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func findLlama() string {
	if p, err := exec.LookPath("llama"); err == nil {
		return p
	}
	return filepath.Join(home, ".local/bin/llama")
}

const usage = `llm: levanta modelos locales con llama.app sin recordar comandos

Uso:
  llm                 selector interactivo (↑/↓, enter carga, d descarga, q sale)
  llm up <modelo>     carga un modelo (descarga el que esté activo)
  llm down            descarga todos los modelos (libera la VRAM)
  llm ps | ls         lista los modelos y su estado
  llm start | stop | restart | status
                      maneja el servicio de fondo (router de llama.app)
  llm logs [-f]       muestra el log del servicio
  llm edit            abre los presets en $EDITOR y reinicia el servicio
  llm opencode        imprime el bloque de provider para opencode.json
  llm web             abre la interfaz web del router

Presets: %s
API:     %s/v1  (OpenAI compatible; el campo "model" elige el preset)
`

func main() {
	args := os.Args[1:]
	cmd := ""
	if len(args) > 0 {
		cmd = args[0]
	}
	var err error
	switch cmd {
	case "":
		err = runPicker()
	case "up", "load", "run":
		if len(args) < 2 {
			err = errors.New("falta el nombre del modelo; mira `llm ls`")
			break
		}
		err = cmdUp(args[1])
	case "down", "unload":
		err = cmdDown()
	case "ps", "ls", "list":
		err = cmdList()
	case "start":
		err = ensureService(true)
	case "stop":
		err = runLlama("service", "stop")
	case "restart":
		_ = runLlama("service", "stop")
		err = ensureService(true)
	case "status":
		err = runLlama("service", "status")
	case "logs", "log":
		err = cmdLogs(len(args) > 1 && args[1] == "-f")
	case "edit":
		err = cmdEdit()
	case "opencode":
		err = cmdOpencode()
	case "web":
		if err = ensureService(false); err == nil {
			err = exec.Command("xdg-open", baseURL).Start()
		}
	case "-h", "--help", "help":
		fmt.Printf(usage, presetPath, baseURL)
	default:
		fmt.Fprintf(os.Stderr, "comando desconocido: %s\n\n", cmd)
		fmt.Printf(usage, presetPath, baseURL)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, styleErr.Render("✗ ")+err.Error())
		os.Exit(1)
	}
}

// ---------- presets file ----------

type preset struct {
	Name string
	Desc string // comment lines right above the [section]
	File string // value of model =
}

func readPresets() ([]preset, error) {
	data, err := os.ReadFile(presetPath)
	if err != nil {
		return nil, fmt.Errorf("no puedo leer los presets (%s): %w", presetPath, err)
	}
	var out []preset
	var comments []string
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		switch {
		case line == "":
			comments = nil
		case strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#"):
			comments = append(comments, strings.TrimSpace(strings.TrimLeft(line, ";#")))
		case strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]"):
			name := strings.TrimSpace(line[1 : len(line)-1])
			if name != "*" {
				out = append(out, preset{Name: name, Desc: strings.Join(comments, " ")})
			}
			comments = nil
		default:
			comments = nil // a key line breaks the run: comments above it were about the key
			if k, v, ok := strings.Cut(line, "="); ok && len(out) > 0 && strings.TrimSpace(k) == "model" {
				out[len(out)-1].File = strings.TrimSpace(v)
			}
		}
	}
	return out, nil
}

// ---------- router API ----------

type modelStatus struct {
	ID     string `json:"id"`
	Status struct {
		Value  string `json:"value"`
		Failed bool   `json:"failed"`
	} `json:"status"`
}

var client = &http.Client{Timeout: 5 * time.Second}

func serviceUp() bool {
	r, err := client.Get(baseURL + "/health")
	if err != nil {
		return false
	}
	r.Body.Close()
	return r.StatusCode == 200
}

func ensureService(verbose bool) error {
	if serviceUp() {
		if verbose {
			fmt.Println(styleOK.Render("●") + " el servicio ya está corriendo en " + baseURL)
		}
		return nil
	}
	if _, err := os.Stat(presetPath); err != nil {
		return fmt.Errorf("no existe %s", presetPath)
	}
	c := exec.Command(llamaBin, "service", "start",
		"--port", port,
		"--models-preset", presetPath,
		"--models-max", "1")
	c.Env = append(os.Environ(), "PATH=/opt/cuda/bin:"+os.Getenv("PATH"))
	out, err := c.CombinedOutput()
	if err != nil {
		return fmt.Errorf("no pude arrancar el servicio: %v\n%s", err, out)
	}
	for i := 0; i < 50 && !serviceUp(); i++ {
		time.Sleep(200 * time.Millisecond)
	}
	if !serviceUp() {
		return errors.New("el servicio no responde; revisa `llm logs`")
	}
	if verbose {
		fmt.Println(styleOK.Render("●") + " servicio arrancado en " + baseURL)
	}
	return nil
}

func listModels() (map[string]modelStatus, error) {
	r, err := client.Get(baseURL + "/v1/models")
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	var body struct {
		Data []modelStatus `json:"data"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return nil, err
	}
	m := map[string]modelStatus{}
	for _, d := range body.Data {
		m[d.ID] = d
	}
	return m, nil
}

func post(path, model string) error {
	b, _ := json.Marshal(map[string]string{"model": model})
	r, err := client.Post(baseURL+path, "application/json", bytes.NewReader(b))
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		msg, _ := io.ReadAll(r.Body)
		return fmt.Errorf("%s %s: %s", path, model, strings.TrimSpace(string(msg)))
	}
	return nil
}

func statusOf(m map[string]modelStatus, name string) string {
	s, ok := m[name]
	if !ok {
		return "?"
	}
	if s.Status.Failed && s.Status.Value != "loaded" && s.Status.Value != "loading" {
		return "failed"
	}
	return s.Status.Value
}

// unloadOthers frees VRAM before a load so the new model gets the whole GPU.
func unloadOthers(keep string) error {
	m, err := listModels()
	if err != nil {
		return err
	}
	busy := func(m map[string]modelStatus, name string) bool {
		st := statusOf(m, name)
		return name != keep && (st == "loaded" || st == "loading")
	}
	for name := range m {
		if busy(m, name) {
			if err := post("/models/unload", name); err != nil {
				return err
			}
		}
	}
	// unload is asynchronous: wait until the router has really freed them
	for i := 0; i < 150; i++ {
		if m, err = listModels(); err != nil {
			return err
		}
		pending := false
		for name := range m {
			pending = pending || busy(m, name)
		}
		if !pending {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return errors.New("los modelos activos no terminaron de descargarse")
}

// waitLoaded polls until the model is ready; tick is called on each poll.
func waitLoaded(name string, tick func(elapsed time.Duration)) error {
	start := time.Now()
	sawLoading := false
	for time.Since(start) < 10*time.Minute {
		m, err := listModels()
		if err != nil {
			return err
		}
		switch statusOf(m, name) {
		case "loaded":
			return nil
		case "loading":
			sawLoading = true
		case "failed", "unloaded":
			if sawLoading || time.Since(start) > 5*time.Second {
				return fmt.Errorf("%s no cargó; últimas líneas del log:\n%s", name, tailLog(15))
			}
		}
		if tick != nil {
			tick(time.Since(start))
		}
		time.Sleep(400 * time.Millisecond)
	}
	return errors.New("tiempo de espera agotado")
}

func loadModel(name string) error {
	ps, err := readPresets()
	if err != nil {
		return err
	}
	found := false
	for _, p := range ps {
		found = found || p.Name == name
	}
	if !found {
		return fmt.Errorf("no hay un preset llamado %q; mira `llm ls`", name)
	}
	if err := ensureService(false); err != nil {
		return err
	}
	if err := unloadOthers(name); err != nil {
		return err
	}
	return post("/models/load", name)
}

// ---------- commands ----------

func cmdUp(name string) error {
	if err := loadModel(name); err != nil {
		return err
	}
	err := waitLoaded(name, func(e time.Duration) {
		fmt.Printf("\r%s cargando %s… %ds ", spinner(e), name, int(e.Seconds()))
	})
	fmt.Print("\r\033[K")
	if err != nil {
		return err
	}
	printReady(name)
	return nil
}

func printReady(name string) {
	fmt.Println(styleOK.Render("●") + " " + styleName.Render(name) + " listo")
	fmt.Println(styleDim.Render("  endpoint  ") + baseURL + "/v1")
	fmt.Println(styleDim.Render("  model     ") + name)
}

func cmdDown() error {
	if !serviceUp() {
		fmt.Println("el servicio no está corriendo")
		return nil
	}
	if err := unloadOthers(""); err != nil {
		return err
	}
	fmt.Println(styleOK.Render("●") + " modelos descargados, VRAM libre (el servicio sigue escuchando)")
	return nil
}

func cmdList() error {
	ps, err := readPresets()
	if err != nil {
		return err
	}
	var m map[string]modelStatus
	if serviceUp() {
		m, _ = listModels()
	}
	w := 0
	for _, p := range ps {
		w = max(w, len(p.Name))
	}
	for _, p := range ps {
		st := "servicio apagado"
		if m != nil {
			st = statusOf(m, p.Name)
		}
		fmt.Printf("%s %-*s  %-9s %s\n", badge(st), w, p.Name, st, styleDim.Render(p.Desc))
	}
	return nil
}

func cmdLogs(follow bool) error {
	args := []string{"-n", "60", serviceLog}
	if follow {
		args = []string{"-n", "60", "-F", serviceLog}
	}
	c := exec.Command("tail", args...)
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	return c.Run()
}

func tailLog(n int) string {
	out, _ := exec.Command("tail", "-n", fmt.Sprint(n), serviceLog).Output()
	return string(out)
}

func cmdEdit() error {
	ed := envOr("VISUAL", envOr("EDITOR", "nano"))
	c := exec.Command("sh", "-c", ed+` "$1"`, "sh", presetPath)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		return err
	}
	if serviceUp() {
		fmt.Println("reiniciando el servicio para aplicar los cambios…")
		_ = runLlama("service", "stop")
		return ensureService(true)
	}
	return nil
}

func cmdOpencode() error {
	ps, err := readPresets()
	if err != nil {
		return err
	}
	models := map[string]any{}
	for _, p := range ps {
		m := map[string]any{
			"name":      p.Name + " (local)",
			"tool_call": true,
			"limit":     map[string]any{"context": 40960, "output": 8192},
		}
		if strings.Contains(p.Name, "vision") {
			m["attachment"] = true
			m["modalities"] = map[string]any{"input": []string{"text", "image"}, "output": []string{"text"}}
		}
		models[p.Name] = m
	}
	cfg := map[string]any{
		"$schema": "https://opencode.ai/config.json",
		"provider": map[string]any{
			"local": map[string]any{
				"npm":     "@ai-sdk/openai-compatible",
				"name":    "llama.app local",
				"options": map[string]any{"baseURL": baseURL + "/v1"},
				"models":  models,
			},
		},
	}
	b, _ := json.MarshalIndent(cfg, "", "  ")
	fmt.Println(string(b))
	names := make([]string, 0, len(ps))
	for _, p := range ps {
		names = append(names, "local/"+p.Name)
	}
	sort.Strings(names)
	fmt.Fprintln(os.Stderr, styleDim.Render("\n# Pega esto en ~/.config/opencode/opencode.json y elige el modelo con /models ("+strings.Join(names, ", ")+")."))
	fmt.Fprintln(os.Stderr, styleDim.Render("# El router carga el modelo elegido solo; no hace falta `llm up` antes."))
	return nil
}

func runLlama(args ...string) error {
	c := exec.Command(llamaBin, args...)
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	return c.Run()
}

func spinner(e time.Duration) string {
	frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	return styleWarn.Render(frames[int(e/(100*time.Millisecond))%len(frames)])
}
