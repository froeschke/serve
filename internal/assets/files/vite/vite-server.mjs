import fs from 'node:fs'
import path from 'node:path'
import { createServer, mergeConfig, loadConfigFromFile } from 'vite'

const root = process.env.SERVE_APP_ROOT || process.cwd()
const host = process.env.SERVE_VITE_HOST || '0.0.0.0'
const port = Number(process.env.SERVE_VITE_PORT || 5173)
const publicHost = process.env.SERVE_VITE_PUBLIC_HOST
const publicProtocol = process.env.SERVE_VITE_PUBLIC_PROTOCOL || 'https'
const publicPort = Number(process.env.SERVE_VITE_PUBLIC_PORT || 443)
const hotFile = process.env.SERVE_VITE_HOT_FILE || path.join(root, 'public', 'hot')
const configPath = process.env.SERVE_VITE_CONFIG || undefined

if (!publicHost) {
  console.error('[serve] SERVE_VITE_PUBLIC_HOST is required')
  process.exit(1)
}

const hotURL = `${publicProtocol}://${publicHost}`

async function main() {
  let loaded = null
  if (configPath) {
    loaded = await loadConfigFromFile({ command: 'serve', mode: 'development' }, configPath, root)
  }
  const base = loaded?.config || {}
  const override = {
    root,
    server: {
      host,
      port,
      strictPort: true,
      https: false,
      origin: hotURL,
      cors: true,
      allowedHosts: [publicHost, 'localhost', '.localhost'],
      hmr: {
        host: publicHost,
        protocol: 'wss',
        clientPort: publicPort,
      },
    },
  }
  const config = mergeConfig(base, override)
  const server = await createServer(config)
  await server.listen()

  const writeHot = () => {
    try {
      fs.mkdirSync(path.dirname(hotFile), { recursive: true })
      fs.writeFileSync(hotFile, hotURL + '\n')
    } catch (err) {
      console.error('[serve] could not write hot file:', err)
    }
  }
  writeHot()
  const timer = setInterval(writeHot, 1000)
  timer.unref?.()

  const shutdown = async () => {
    clearInterval(timer)
    try {
      if (fs.existsSync(hotFile) && fs.readFileSync(hotFile, 'utf8').trim() === hotURL) {
        fs.unlinkSync(hotFile)
      }
    } catch (err) {
      console.error('[serve] could not remove hot file:', err)
    }
    try {
      await server.close()
    } finally {
      process.exit(0)
    }
  }
  process.on('SIGTERM', shutdown)
  process.on('SIGINT', shutdown)

  server.printUrls()
}

main().catch((err) => {
  console.error('[serve] Vite bridge failed:', err)
  process.exit(1)
})
