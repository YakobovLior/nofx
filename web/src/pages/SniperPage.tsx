import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { ArrowUpRight, Crosshair, Plus, X } from 'lucide-react'
import { getAuthHeaders, handleJSONResponse } from '../lib/api/helpers'
import { ROUTES } from '../router/paths'
import { StrategyStudioPage } from './StrategyStudioPage'
import './sniper.css'

type State = {
  symbols: string[]
  running: boolean
  created: boolean
  interval: number
  riskPercent: number
  minRewardRisk: number
  maxRewardRisk: number
  model?: string
  last?: {
    timestamp: string
    error_message?: string
    execution_log: string[]
    decisions: {symbol:string; action:string; leverage:number; reasoning:string}[]
  }
}

async function settings(payload?: {symbols:string[]; previous:string[]; interval:number; previousInterval:number; riskPercent:number; previousRiskPercent:number; minRewardRisk:number; maxRewardRisk:number; previousMinRewardRisk:number; previousMaxRewardRisk:number}) {
  return handleJSONResponse<State>(await fetch('/api/sniper', {
    method: payload ? 'PUT' : 'GET',
    headers: getAuthHeaders(),
    body: payload ? JSON.stringify(payload) : undefined,
  }))
}

export function SniperPage() {
  const [studio,setStudio] = useState(false)
  return <>
    <nav className="sn-modes" aria-label="Strategy mode">
      <button aria-pressed={!studio} onClick={()=>setStudio(false)}>AI Sniper</button>
      <button aria-pressed={studio} onClick={()=>setStudio(true)}>Strategy Studio</button>
    </nav>
    {studio ? <StrategyStudioPage/> : <Watchlist/>}
  </>
}

function Watchlist(){
  const [state,setState]=useState<State>()
  const [draft,setDraft]=useState<string[]>([])
  const [input,setInput]=useState('')
  const [interval, setIntervalDraft] = useState('10')
  const [risk, setRiskDraft] = useState('10')
  const [minRR, setMinRR] = useState('1.5')
  const [maxRR, setMaxRR] = useState('2')
  const [error,setError]=useState('')
  const [notice,setNotice]=useState('')
  const [busy,setBusy]=useState(false)
  useEffect(()=>{
    let live=true
    settings().then(data=>{if(live){setState(data);setDraft(data.symbols);setIntervalDraft(String(data.interval));setRiskDraft(String(data.riskPercent));setMinRR(String(data.minRewardRisk));setMaxRR(String(data.maxRewardRisk))}})
      .catch(e=>{if(live)setError(e.message)})
    return ()=>{live=false}
  },[])
  useEffect(()=>{
    if(!state?.created)return
    const timer=setInterval(()=>{ void settings().then(data=>setState(old=>old?{...old,last:data.last,running:data.running,model:data.model}:old)).catch(()=>{}) },30000)
    return ()=>clearInterval(timer)
  },[state?.created])
  function change(next:string[]){setDraft(next);setNotice('');setError('')}
  function add(){
    const symbols=input.trim().toUpperCase().split(/[,\s]+/).map(s=>s.endsWith('USDT')?s:s+'USDT')
    if(symbols.some(s=>!/^[A-Z0-9]{1,24}USDT$/.test(s)))return setError('Enter coin tickers or USDT symbols.')
    const next=Array.from(new Set([...draft,...symbols]))
    if(next.length>10)return setError('Select up to 10 contracts.')
    change(next);setInput('')
  }
  async function save(){
    if(!state)return
    setBusy(true);setError('');setNotice('')
    try{
      const next=await settings({symbols:draft,previous:state.symbols,interval:Number(interval),previousInterval:state.interval,riskPercent:Number(risk),previousRiskPercent:state.riskPercent,minRewardRisk:Number(minRR),maxRewardRisk:Number(maxRR),previousMinRewardRisk:state.minRewardRisk,previousMaxRewardRisk:state.maxRewardRisk})
      setState(next);setDraft(next.symbols);setIntervalDraft(String(next.interval));setRiskDraft(String(next.riskPercent))
      setMinRR(String(next.minRewardRisk));setMaxRR(String(next.maxRewardRisk))
      setNotice(next.running?'Saved. Updated for the next cycle.':'Saved. Sniper is stopped. Start it in Config → Autopilot when ready.')
    }catch(e){setError((e as Error).message)}finally{setBusy(false)}
  }
  const watchlistDirty=state?.symbols.join()!==draft.join()
  const intervalDirty=!!state && interval!==String(state.interval)
  const riskDirty=!!state && risk!==String(state.riskPercent)
  const ratioDirty=!!state && (minRR!==String(state.minRewardRisk)||maxRR!==String(state.maxRewardRisk))
  const validRatio=Number.isFinite(Number(minRR))&&Number.isFinite(Number(maxRR))&&Number(minRR)>0&&Number(maxRR)>=Number(minRR)
  const dirty=watchlistDirty||intervalDirty||riskDirty||ratioDirty
  const validRisk=risk.trim()!=='' && Number.isFinite(Number(risk)) && Number(risk)>=0.1 && Number(risk)<=100
  const validInterval=/^\d+$/.test(interval)&&Number(interval)>=1&&Number(interval)<=1440
  return <main className="sn-wrap">
    <div className="sn-kicker"><Crosshair size={16}/> BYBIT DEMO · USDT PERPETUALS</div>
    <h1>Autonomous AI Sniper</h1>
    <p>You choose the markets and risk budget. Gemini chooses the timeframes, leverage, entries, stop loss and take profit. NOFX calculates position size.</p>
    <div className="sn-grid">
      <section>
        <div className="sn-line"><h2>Allowed coins</h2><span>{draft.length} / 10</span></div>
        <form onSubmit={e=>{e.preventDefault();add()}}>
          <input aria-label="Coin tickers" placeholder="BTC, ETH or SOLUSDT" value={input} disabled={busy||!state} onChange={e=>{setInput(e.target.value);setError('');setNotice('')}}/>
          <button disabled={busy||!input.trim()}><Plus size={16}/> Add</button>
        </form>
        <div className="sn-coins">
          {draft.map(s=><button key={s} aria-label={'Remove '+s} disabled={busy} onClick={()=>change(draft.filter(x=>x!==s))}>{s} <X size={14}/></button>)}
          {!draft.length&&<p>{state?'No coins selected. An empty saved list prevents new decisions.':'Loading…'}</p>}
        </div>
        <p>Saving validates contracts with Bybit. Removing a coin stops Sniper managing it. Existing positions and protective orders remain on the exchange.</p>
        <div className="sn-line">
          <button className="sn-primary" onClick={save} disabled={!state||busy||!validInterval||!validRisk||!validRatio||!!input.trim()||(!dirty&&state.created)}>{busy?'Checking…':state?.created?'Save settings':'Create stopped Sniper'}</button>
          {dirty&&state&&<button onClick={()=>{change(state.symbols);setInput('');setIntervalDraft(String(state.interval));setRiskDraft(String(state.riskPercent));setMinRR(String(state.minRewardRisk));setMaxRR(String(state.maxRewardRisk))}} disabled={busy}>Undo edits</button>}
        </div>
        {error&&<p role="alert">{error}</p>}
        {notice&&<p role="status">{notice}</p>}
      </section>
      <section>
        <div className="sn-line"><h2>Autopilot</h2><strong>{!state?'…':state.running?'Running':state.created?'Stopped':'Not created'}</strong></div>
        <dl>
          <div className="sn-line"><dt>Model</dt><dd>{state?.model || 'Gemini'}</dd></div>
          <div className="sn-line">
            <dt><label htmlFor="sniper-interval">Decision interval</label></dt>
            <dd><input id="sniper-interval" type="number" min={1} max={1440} step={1} value={interval}
              disabled={!state || busy} aria-invalid={!validInterval}
              onChange={e => { setIntervalDraft(e.target.value);setNotice('');setError('') }}/> min</dd>
          </div>
          <div className="sn-line"><dt>Candle intervals</dt><dd>1m – 1d · up to 4</dd></div>
          <div className="sn-line"><dt>Leverage</dt><dd>1–20×</dd></div>
          <div className="sn-line">
            <dt><label htmlFor="sniper-risk">Risk per position</label></dt>
            <dd><input id="sniper-risk" type="number" min={0.1} max={100} step="any" value={risk}
              disabled={!state || busy} aria-invalid={!validRisk}
              onChange={e=>{setRiskDraft(e.target.value);setNotice('');setError('')}}/> %</dd>
          </div>
          <div className="sn-line">
            <dt><label htmlFor="sniper-min-rr">Minimum reward-to-risk</label></dt>
            <dd><input id="sniper-min-rr" type="number" min="0" step="any" value={minRR} disabled={!state||busy} onChange={e=>{setMinRR(e.target.value);setNotice('')}}/> ×</dd>
          </div>
          <div className="sn-line">
            <dt><label htmlFor="sniper-max-rr">Maximum reward-to-risk</label></dt>
            <dd><input id="sniper-max-rr" type="number" min="0" step="any" value={maxRR} disabled={!state||busy} onChange={e=>{setMaxRR(e.target.value);setNotice('')}}/> ×</dd>
          </div>
        </dl>
        {!validRatio&&<p role="alert">Enter positive ratios with maximum at least minimum.</p>}
        <p>New entries outside this range are skipped. Existing positions remain unchanged.</p>
        {!validInterval && <p role="alert">Enter a whole number between 1 and 1440 minutes.</p>}
        <p>Stops can slip. Avoid running another bot on the same coins. Gemini calls can incur fees.</p>
        <Link to={ROUTES.traders+'?view=autopilot'}>Manage Autopilot <ArrowUpRight size={15}/></Link>
      </section>
    </div>
    <section>
      <div className="sn-line"><h2>Latest cycle</h2><Link to={ROUTES.dashboard}>Dashboard <ArrowUpRight size={15}/></Link></div>
      {state?.last?<><p>{new Date(state.last.timestamp).toLocaleString()}</p>
        {state.last.execution_log?.map((line,i)=><p key={i}>{line}</p>)}
        {state.last.decisions?.map(d=><p key={d.symbol}><b>{d.symbol} · {d.action} {d.leverage>0?d.leverage+'×':''}</b> {d.reasoning}</p>)}
        {state.last.error_message&&<p role="alert">{state.last.error_message}</p>}</>:<p>Timeframes, actions and reasons will appear after the first cycle.</p>}
    </section>
  </main>
}
