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
  model?: string
  last?: {
    timestamp: string
    error_message?: string
    execution_log: string[]
    decisions: {symbol:string; action:string; leverage:number; reasoning:string}[]
  }
}

async function settings(payload?: {symbols:string[]; previous:string[]}) {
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
  const [error,setError]=useState('')
  const [notice,setNotice]=useState('')
  const [busy,setBusy]=useState(false)
  useEffect(()=>{
    let live=true
    settings().then(data=>{if(live){setState(data);setDraft(data.symbols)}})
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
      const next=await settings({symbols:draft,previous:state.symbols})
      setState(next);setDraft(next.symbols)
      setNotice(next.running?'Saved. Updated for the next cycle.':'Saved. Sniper is stopped. Start it in Config → Autopilot when ready.')
    }catch(e){setError((e as Error).message)}finally{setBusy(false)}
  }
  const dirty=state?.symbols.join()!==draft.join()
  return <main className="sn-wrap">
    <div className="sn-kicker"><Crosshair size={16}/> BYBIT DEMO · USDT PERPETUALS</div>
    <h1>Autonomous AI Sniper</h1>
    <p>You choose the markets. Gemini chooses the timeframes, size, leverage, entries and exits.</p>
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
          <button className="sn-primary" onClick={save} disabled={!state||busy||!!input.trim()||(!dirty&&state.created)}>{busy?'Checking…':state?.created?'Save watchlist':'Create stopped Sniper'}</button>
          {dirty&&state&&<button onClick={()=>{change(state.symbols);setInput('')}} disabled={busy}>Undo edits</button>}
        </div>
        {error&&<p role="alert">{error}</p>}
        {notice&&<p role="status">{notice}</p>}
      </section>
      <section>
        <div className="sn-line"><h2>Autopilot</h2><strong>{!state?'…':state.running?'Running':state.created?'Stopped':'Not created'}</strong></div>
        <dl>{[['Model',state?.model || 'Gemini'],['Decision cycle',(state?.interval||5)+' min'],['Candle intervals','1m – 1d · up to 4'],['Leverage','1–20×'],['Est. loss at stop','≤ 1% equity / entry']].map(([a,b])=><div className="sn-line" key={a}><dt>{a}</dt><dd>{b}</dd></div>)}</dl>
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
