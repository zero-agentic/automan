# Providers' logos

Settings › Providers shows each provider Automan lists with its logo (`providerLogos` in `apps/desktop/ui/icons.go`), in its own colors; a logo of one color takes the color of the text, so it follows the light and dark themes. A provider the person adds shows the letter of its name.

The files are [LobeHub Icons](https://github.com/lobehub/lobe-icons), npm [`@lobehub/icons-static-svg`](https://www.npmjs.com/package/@lobehub/icons-static-svg) 1.107.0, MIT License, see [LICENSE](LICENSE). The logos are the trademarks of their owners.

Each is copied unchanged from `icons/<name>.svg` in the package, the `-color` file where it has one, renamed for the provider:

| File | From |
| --- | --- |
| `anthropic.svg` | `anthropic.svg` |
| `openai.svg` | `openai.svg` |
| `deepseek.svg` | `deepseek-color.svg` |
| `gemini.svg` | `gemini-color.svg` |
| `kimi.svg` | `kimi-color.svg` |
| `openrouter.svg` | `openrouter.svg` (its `-color` file is lime, which white hides) |
| `qwen.svg` | `qwen-color.svg` |
| `siliconflow.svg` | `siliconcloud-color.svg` |
| `volcengine.svg` | `volcengine-color.svg` |
| `zhipu.svg` | `zhipu-color.svg` |
| `ollama.svg` | `ollama.svg` |
| `lmstudio.svg` | `lmstudio.svg` |

Rapid-MLX has no logo there, nor a vector one of its own, and shows its letter.

A new provider in `harness/ai/providers` needs its logo here, and `TestProviderLogos` checks that every provider has one and every file is used.
