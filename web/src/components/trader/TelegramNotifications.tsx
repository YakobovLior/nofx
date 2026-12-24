import { useEffect, useState } from 'react'
import { Send } from 'lucide-react'
import { API_BASE, CryptoService, httpClient } from '../../lib/api/helpers'

type Settings = {
  hasBotToken: boolean
  chatId: string
  enabled: boolean
  notifyOpened: boolean
  notifyClosed: boolean
  notifyRejected: boolean
  tokenFromEnv: boolean
  chatFromEnv: boolean
}
const initial: Settings = {
  hasBotToken: false, chatId: '', enabled: false, notifyOpened: true,
  notifyClosed: true, notifyRejected: true, tokenFromEnv: false, chatFromEnv: false,
}

export function TelegramNotifications() {
  const [settings, setSettings] = useState(initial)
  const [token, setToken] = useState('')
  const [busy, setBusy] = useState(false)
  const [loaded, setLoaded] = useState(false)
  const [notice, setNotice] = useState('')
  const endpoint = API_BASE + '/telegram-notifications'
  useEffect(() => {
    let active = true
    httpClient.get<Settings>(endpoint).then((r) => {
      if (!active) return
      if (r.success && r.data) { setSettings(r.data); setLoaded(true) }
      else setNotice('Could not load Telegram settings.')
    }).catch(() => { if (active) setNotice('Could not load Telegram settings.') })
    return () => { active = false }
  }, [endpoint])
  async function save() {
    setBusy(true); setNotice('')
    try {
      const payload = { botToken: token, chatId: settings.chatId, enabled: settings.enabled,
        notifyOpened: settings.notifyOpened, notifyClosed: settings.notifyClosed, notifyRejected: settings.notifyRejected }
      const config = await CryptoService.fetchCryptoConfig()
      let body: unknown = payload
      if (config.transport_encryption) {
        await CryptoService.initialize(await CryptoService.fetchPublicKey())
        body = await CryptoService.encryptSensitiveData(JSON.stringify(payload),
          localStorage.getItem('user_id') || '', sessionStorage.getItem('session_id') || '')
      }
      const r = await httpClient.put<Settings>(endpoint, body)
      if (!r.success || !r.data) throw new Error(r.message || 'Could not save settings.')
      setSettings(r.data); setToken(''); setNotice('Telegram settings saved.')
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
    <div className="config-card-body telegram-settings">
      <label><input type="checkbox" checked={settings.enabled}
        disabled={!loaded || busy} onChange={e => setSettings({...settings, enabled: e.target.checked})} /> Enable notifications</label>
      <label>Bot token
        <input type="password" autoComplete="new-password" value={token}
          disabled={!loaded || busy || settings.tokenFromEnv}
          placeholder={settings.tokenFromEnv ? 'Managed by environment' : settings.hasBotToken ? 'Saved · leave blank to keep' : 'Bot token from BotFather'}
          onChange={e => setToken(e.target.value)} />
      </label>
      <label>Chat ID
        <input value={settings.chatId} disabled={!loaded || busy || settings.chatFromEnv}
          placeholder="Telegram chat ID" onChange={e => setSettings({...settings, chatId: e.target.value})} />
      </label>
      <label><input type="checkbox" checked={settings.notifyOpened} disabled={!loaded || busy}
        onChange={e => setSettings({...settings, notifyOpened: e.target.checked})} /> Position opened</label>
      <label><input type="checkbox" checked={settings.notifyClosed} disabled={!loaded || busy}
        onChange={e => setSettings({...settings, notifyClosed: e.target.checked})} /> Position closed</label>
      <label><input type="checkbox" checked={settings.notifyRejected ?? true} disabled={!loaded || busy}
        onChange={e => setSettings({...settings, notifyRejected: e.target.checked})} /> Order failed or blocked</label>
      <div className="telegram-actions">
        <button className="config-primary" disabled={!loaded || busy} onClick={() => void save()}>Save settings</button>
        <button disabled={!loaded || busy || !settings.hasBotToken || !settings.chatId} onClick={() => void test()}>Send test message</button>
      </div>
      {notice && <p role="status">{notice}</p>}
    </div>
    <footer>Use the same bot token and chat ID as AITrader. Save before testing. Alerts run while the NOFX backend is online.</footer>
  </section>
}
