#!/bin/sh
# Regenera assets/hello.wasm: un módulo de WebAssembly vacío (cabecera y versión).
set -eu
printf '\000asm\001\000\000\000' > "$1"
