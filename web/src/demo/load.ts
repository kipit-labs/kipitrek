// The demo's files, gzipped by the build: GitHub Pages wouldn't. The page is told how far they are, all together.
let size = 0
let read = 0

/** The file at url as it is, gzipped. */
export async function packed(url: string): Promise<Response> {
  const res = await fetch(url)
  if (!res.ok || !res.body) throw new Error(`${url.split('/').pop()}: ${res.status}`)
  size += Number(res.headers.get('Content-Length'))
  const counted = new TransformStream<Uint8Array<ArrayBuffer>, Uint8Array<ArrayBuffer>>({
    transform(part, to) {
      read += part.length
      if (size) self.postMessage(Math.min(read / size, 1))
      to.enqueue(part)
    },
  })
  return new Response(res.body.pipeThrough(counted))
}

export async function load(url: string): Promise<Response> {
  const res = await packed(url)
  return new Response(res.body!.pipeThrough(new DecompressionStream('gzip')), { headers: { 'Content-Type': 'application/wasm' } })
}

export const program = (res: Promise<Response>) => WebAssembly.compileStreaming(res)
