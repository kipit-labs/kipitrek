import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'

import { setPageTitle } from '@kipit-labs/kipitidy/page-title'
import { listenForInstall } from '@kipit-labs/kipitidy/use-install'
import './index.css'
import './i18n'
import App from './App.tsx'

setPageTitle({ app: 'kipitrek' })
listenForInstall() // the browser's install prompt can come before the card mounts

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <App />
  </StrictMode>,
)

if (import.meta.env.PROD && import.meta.env.MODE !== 'demo' && 'serviceWorker' in navigator) {
  navigator.serviceWorker.register('/sw.js')
}
