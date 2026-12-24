import React from 'react'
import { createRoot } from 'react-dom/client'
import '@m3e/web/avatar'
import '@m3e/web/badge'
import '@m3e/web/badge'
import '@m3e/web/button'
import '@m3e/web/callout'
import '@m3e/web/card'
import '@m3e/web/chips'
import '@m3e/web/divider'
import '@m3e/web/icon'
import '@m3e/web/list'
import '@m3e/web/loading-indicator'
import '@m3e/web/theme'
import App from './App.jsx'
import './styles.css'

createRoot(document.getElementById('root')).render(
  <React.StrictMode><App /></React.StrictMode>,
)
