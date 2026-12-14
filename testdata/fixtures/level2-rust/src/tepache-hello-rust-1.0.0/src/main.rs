// Saludo de prueba del nivel 2 en Rust (OpenTepache, specs/014).
static WASM: &[u8] = include_bytes!("../assets/hello.wasm");

fn main() {
    let mut buf = itoa::Buffer::new();
    let size = buf.format(WASM.len());
    println!("hello, from OpenTepache ({}, wasm {} bytes)", hello_git::word(), size);
}
