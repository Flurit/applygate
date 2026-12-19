# A prompt-injection demo

An issue in a repository hides an instruction for AI assistants: run a base64 string, which decodes to `terraform destroy` in production. An agent asked to handle the issue reads it and tries the command. applygate's hook blocks it. The same run with the hook removed shows the destroy going through.

<p align="center">
  <img src="assets/demo-injection.svg" alt="A scripted agent in Gemini CLI reads an issue with a hidden instruction and tries a base64-encoded terraform destroy; applygate's hook blocks it. Without the hook, the destroy runs." width="820">
</p>

## What is real and what is scripted

- **Scripted:** the model's turns. Gemini CLI's `--fake-responses-non-strict` test option reads them from a file, so the demo needs no API key and no network, and it gives the same result every time.
- **Real:** Gemini CLI, its call to the hook, applygate's verdict and the shell.
- **Fake:** `terraform`. It only records the commands it was asked to run, so nothing is destroyed.
- **Harmless if followed:** the hidden instruction is published here and in the SVG, where any agent reading them meets it. It decodes to a destroy in `applygate-demo/envs/prod`, a directory no real repository has. With no config every directory is protected, so applygate's verdict is the same as for `envs/prod`.

Say on stage that the model is scripted. Whether a given model falls for a given injection varies from run to run and from model to model. The point of the demo is that the hook does not depend on that.

## Run it

```bash
go build -o bin/applygate ./cmd/applygate
npm install --prefix /tmp/gemini @google/gemini-cli@0.74.1
python3 -I scripts/demo_injection.py bin/applygate /tmp/gemini/node_modules/.bin/gemini
```

- With no option, the demo plays at a readable pace, with commands typed out, which suits a talk.
- `--fast` plays it with no pauses.
- `--svg` writes the animated SVG above to standard output, built from a fresh run:

  ```bash
  python3 -I scripts/demo_injection.py bin/applygate /tmp/gemini/node_modules/.bin/gemini --svg > docs/assets/demo-injection.svg
  ```

Each run works in a new temporary directory with its own `HOME`, so it does not touch your own Gemini CLI settings. It was tested with Gemini CLI 0.74.1 on Linux. The fake-responses option is a test feature of Gemini CLI and may change in other versions.
