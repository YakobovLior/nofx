import React from 'react'
import ReactDOM from 'react-dom/client'
import App from './App.tsx'
import { Toaster } from 'sonner'
import './index.css'
import './styles/brand.css'
import './styles/dark.css'
import { initializeTheme } from './lib/theme'
import { BrowserRouter } from 'react-router-dom'

initializeTheme()

ReactDOM.createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
    <BrowserRouter>
      <Toaster
        theme="system"
        closeButton
        position="top-center"
        duration={2200}
        toastOptions={{
          className: 'nofx-toast',
        }}
      />
      <App />
    </BrowserRouter>
  </React.StrictMode>
)
