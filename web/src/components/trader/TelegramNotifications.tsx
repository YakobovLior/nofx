import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { ArrowUpRight, Send, X } from 'lucide-react'
import { API_BASE, CryptoService, httpClient } from '../../lib/api/helpers'

type Settings = {
  hasBotToken: boolean
  chatId: string
  enabled: boolean
  tokenFromEnv: boolean
  chatFromEnv: boolean
}
const initial: Settings = {
  hasBotToken: false, chatId: '', enabled: false, tokenFromEnv: false, chatFromEnv: false,
}

export function TelegramNotifications() {
  const [settings, setSettings] = useState(initial)
  const [chatId, setChatId] = useState('')
  const [token, setToken] = useState('')
  const [busy, setBusy] = useState(false)
  const [loaded, setLoaded] = useState(false)
  const [open, setOpen] = useState(false)
  const [notice, setNotice] = useState('')
  const busyRef = useRef(busy)
  busyRef.current = busy
  const trigger = useRef<HTMLButtonElement>(null)
  const closeButton = useRef<HTMLButtonElement>(null)
  const dialog = useRef<HTMLDivElement>(null)
  const endpoint = API_BASE + '/telegram-notifications'
  useEffect(() => {
    let active = true
    httpClient.get<Settings>(endpoint).then((r) => {
      if (!active) return
      if (r.success && r.data) { setSettings(r.data); setChatId(r.data.chatId); setLoaded(true) }
      else setNotice('Could not load Telegram settings.')
    }).catch(() => { if (active) setNotice('Could not load Telegram settings.') })
    return () => { active = false }
  }, [endpoint])
  useEffect(() => {
    if (!open) return
    closeButton.current?.focus()
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !busyRef.current) setOpen(false)
      if (e.key !== 'Tab' || !dialog.current) return
      const items = Array.from(dialog.current.querySelectorAll<HTMLElement>('button:not(:disabled), input:not(:disabled)'))
      if (!items.length) return
      if (e.shiftKey && document.activeElement === items[0]) { e.preventDefault(); items[items.length - 1].focus() }
      else if (!e.shiftKey && document.activeElement === items[items.length - 1]) { e.preventDefault(); items[0].focus() }
    }
    document.addEventListener('keydown', onKey)
    return () => { document.removeEventListener('keydown', onKey); trigger.current?.focus() }
  }, [open])
  function showSettings() {
    setChatId(settings.chatId); setToken(''); setNotice(''); setOpen(true)
  }
  async function save(enabled = settings.enabled) {
    setBusy(true); setNotice('')
    try {
      const payload = { botToken: token, chatId, enabled }
      const config = await CryptoService.fetchCryptoConfig()
      let body: unknown = payload
      if (config.transport_encryption) {
        await CryptoService.initialize(await CryptoService.fetchPublicKey())
        body = await CryptoService.encryptSensitiveData(JSON.stringify(payload),
          localStorage.getItem('user_id') || '', sessionStorage.getItem('session_id') || '')
      }
      const r = await httpClient.put<Settings>(endpoint, body)
      if (!r.success || !r.data) throw new Error(r.message || 'Could not save settings.')
      setSettings(r.data); setChatId(r.data.chatId); setToken(''); setNotice('Telegram settings saved.')
    } catch (e) { setNotice(e instanceof Error ? e.message : 'Could not save settings.') }
    finally { setBusy(false) }
  }
  async function test() {
    setBusy(true); setNotice('')
    try {
      const r = await httpClient.post(endpoint + '/test', {})
      if (!r.success) throw new Error(r.message || 'Telegram test failed.')
      setNotice('Test message sent to Telegram.')
    } catch (e) { setNotice(e instanceof Error ? e.message : 'Telegram test failed.') }
    finally { setBusy(false) }
  }
  return <section className="config-card" aria-labelledby="telegram-title">
    <header>
      <div className="config-section-icon"><Send size={20} /></div>
      <div><h2 id="telegram-title">Telegram notifications</h2>
        <p>Receive Bybit Demo Sniper trade alerts with a [NOFX] label.</p></div>
    </header>
    <div className="config-card-body">
      <article className="config-connection">
        <button ref={trigger} type="button" className="config-connection-main" onClick={showSettings} disabled={!loaded} aria-label="Manage Telegram connection">
          <span className="config-provider-icon"><Send size={22} /></span>
          <span className="config-connection-name"><strong>Telegram</strong><span>Trade notifications</span></span>
          <span className={'config-status ' + (settings.enabled ? 'positive' : '')}>{loaded ? settings.enabled ? 'Enabled' : 'Disabled' : 'Loading…'}</span>
          <ArrowUpRight size={14} />
        </button>
        <div className="config-connection-foot"><span>Trade alerts</span><button disabled={!loaded} onClick={showSettings}>Manage connection</button></div>
      </article>
      {!open && notice && <p role="status">{notice}</p>}
    </div>
    {open && createPortal(<div className="telegram-modal-overlay" onMouseDown={e => { if (e.target === e.currentTarget && !busy) setOpen(false) }}>
      <div ref={dialog} className="telegram-modal" role="dialog" aria-modal="true" aria-labelledby="telegram-modal-title">
        <div className="telegram-modal-heading"><h2 id="telegram-modal-title">Telegram connection</h2>
          <button ref={closeButton} type="button" aria-label="Close Telegram settings" disabled={busy} onClick={() => setOpen(false)}><X size={19} /></button>
        </div>
        <div className="telegram-settings">
          <button type="button" className={'config-status telegram-toggle ' + (settings.enabled ? 'positive' : 'negative')}
            aria-label="Toggle Telegram notifications" aria-pressed={settings.enabled} disabled={busy} onClick={() => void save(!settings.enabled)}>
            {settings.enabled ? 'Enabled' : 'Disabled'}
          </button>
          <label>Bot token
            <input type="password" autoComplete="new-password" value={token} disabled={busy || settings.tokenFromEnv}
              placeholder={settings.tokenFromEnv ? 'Managed by environment' : settings.hasBotToken ? 'Saved · leave blank to keep' : 'Bot token from BotFather'}
              onChange={e => setToken(e.target.value)} />
          </label>
          <label>Chat ID
            <input value={chatId} disabled={busy || settings.chatFromEnv} placeholder="Telegram chat ID" onChange={e => setChatId(e.target.value)} />
          </label>
          <p>Enabled notifications include positions opened, positions closed, and failed or blocked orders.</p>
          <div className="telegram-actions">
            <button className="config-primary" disabled={busy} onClick={() => void save()}>Save settings</button>
            <button disabled={busy || !settings.hasBotToken || !settings.chatId} onClick={() => void test()}>Send test message</button>
          </div>
          {notice && <p role="status">{notice}</p>}
        </div>
        <footer>Use the same bot token and chat ID as AITrader. Alerts run while the NOFX backend is online.</footer>
      </div>
    </div>, document.body)}
  </section>
}
