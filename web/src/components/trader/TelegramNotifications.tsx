import { useEffect, useState } from 'react'
import { Send } from 'lucide-react'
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
  async function save(enabled = settings.enabled) {
    setBusy(true); setNotice('')
    try {
      const payload = { botToken: token, chatId: settings.chatId, enabled }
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
      <button type="button" className={'config-status telegram-toggle ' + (settings.enabled ? 'positive' : 'negative')}
        aria-label="Toggle Telegram notifications" aria-pressed={settings.enabled}
        disabled={!loaded || busy} onClick={() => void save(!settings.enabled)}>
        {settings.enabled ? 'Enabled' : 'Disabled'}
      </button>
    </header>
    <div className="config-card-body telegram-settings">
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
      <p>Enabled notifications include positions opened, positions closed, and failed or blocked orders.</p>
      <div className="telegram-actions">
        <button className="config-primary" disabled={!loaded || busy} onClick={() => void save()}>Save settings</button>
        <button disabled={!loaded || busy || !settings.hasBotToken || !settings.chatId} onClick={() => void test()}>Send test message</button>
      </div>
      {notice && <p role="status">{notice}</p>}
    </div>
    <footer>Use the same bot token and chat ID as AITrader. Alerts run while the NOFX backend is online.</footer>
  </section>
}
