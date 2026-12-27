# llm-picker

Un selector tipo Ollama para modelos GGUF locales, construido encima del **router de [llama.app](https://llama.app)** (`llama service`).

Escribes `llm`, eliges un modelo con las flechas y queda servido en una API compatible con OpenAI. No hace falta recordar los comandos largos de `llama-server`.

```
llm  ·  modelos locales en http://localhost:9931

› ● glimmer        activo  Ganador ronda 2 · 32/32 · ~35 tok/s · todo en GPU
  ○ qwen4                  Contextos largos · lee 25k tokens en ~15 s
  ○ gpt-oss                El más rápido · ~120 tok/s
  ○ lfm3                   Diminuto · elegir herramientas en un arnés

↑/↓ mover · enter cargar · d descargar · D descargar todo · q salir
```

Los presets de ejemplo salen de un benchmark de 15 modelos y 4 runtimes: [local-llm-bench](https://github.com/sifaconer/local-llm-bench), con su [reporte](https://sifaconer.github.io/local-llm-bench/). Ahí se explica por qué cada modelo lleva sus flags (por ejemplo, `ubatch-size = 4096` para Qwen4 o el thinking apagado).

## Cómo funciona

El trabajo pesado lo hace el router de llama.app:

- lanza un `llama-server` por modelo;
- carga y descarga modelos bajo demanda, usando el campo `model` de cada petición;
- expone `/v1/chat/completions` y el resto de la API.

`llm` se encarga del resto:

- mantiene un archivo de presets con los flags ajustados de cada modelo;
- arranca el servicio cuando lo necesitas (nunca solo);
- deja cargado un único modelo a la vez, para que tenga toda la VRAM;
- trae el selector interactivo y comandos cortos.

## Requisitos

- El CLI de llama.app (`curl -LsSf https://llama.app/install.sh | sh`), que deja `llama` en el `PATH`.
- Go 1.27 o superior para compilar.

## Instalación

```sh
go build -o llm .
cp llm ~/.local/bin/
mkdir -p ~/.config/llm
cp examples/models.ini ~/.config/llm/models.ini   # cambia las rutas a tus .gguf
```

## Uso

| Comando | Qué hace |
|---|---|
| `llm` | Abre el selector interactivo |
| `llm up <modelo>` | Carga un modelo y descarga el que esté activo |
| `llm down` | Descarga todos los modelos y libera la VRAM |
| `llm ls` | Lista los presets y su estado |
| `llm start` · `stop` · `restart` · `status` | Maneja el servicio de fondo |
| `llm logs [-f]` | Muestra el log del servicio |
| `llm edit` | Abre los presets en `$EDITOR` y reinicia el servicio |
| `llm opencode` | Imprime el bloque de provider para `opencode.json` |
| `llm web` | Abre la interfaz web del router |

## Presets

`~/.config/llm/models.ini` tiene una sección por modelo. Las claves son los flags largos de `llama-server`, sin `--`. La sección `[*]` define los valores comunes. Los comentarios que van justo encima de una sección se muestran como su descripción en el selector.

```ini
[*]
ctx-size = 40960
flash-attn = on
fit = on
jinja = true

; Contextos largos · lee 25k tokens en ~15 s
[qwen4]
model = /ruta/a/Qwen4-35B-A3B-UD-Q4_K_XL-00001-of-00002.gguf
batch-size = 4096
ubatch-size = 4096
chat-template-kwargs = {"enable_thinking":false}
```

## OpenCode

```sh
llm opencode > ~/.config/opencode/opencode.json   # o fusiónalo con tu configuración actual
```

En OpenCode eliges `local/<modelo>` con `/models` y el router carga ese modelo automáticamente.

## Variables de entorno

| Variable | Por defecto |
|---|---|
| `LLM_PORT` | `9931` |
| `LLM_PRESETS` | `~/.config/llm/models.ini` |
| `LLM_LLAMA` | `llama` en el `PATH`, o `~/.local/bin/llama` |
