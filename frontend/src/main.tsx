import { DesignProvider } from './app/DesignProvider'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import '@fontsource/geist/latin-400.css'
import '@fontsource/geist/latin-600.css'
import '@fontsource/geist/latin-700.css'
import '@fontsource-variable/noto-sans-sc'
import { AuthGate } from './features/auth/AuthGate'
import './shared/styles/base.css'
import './shared/styles/shell.css'
import './shared/styles/overview.css'

createRoot(document.getElementById('root')!).render(
  <StrictMode><DesignProvider><AuthGate /></DesignProvider></StrictMode>,
)
