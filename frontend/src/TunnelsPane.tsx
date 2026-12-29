import {useEffect,useState} from 'react';
import {rpc} from './rpc';
type Tunnel={id:string;hostId:string;local:string;remote:string};
export function TunnelsPane({host,secret,ready}:{host:string;secret:string;ready:boolean}){
 const [rows,setRows]=useState<Tunnel[]>([]),[local,setLocal]=useState(0),[remote,setRemote]=useState('127.0.0.1'),[port,setPort]=useState(5432),[busy,setBusy]=useState(false),[error,setError]=useState('');
 async function refresh(){setRows(await rpc<Tunnel[]>('Tunnels'))}
 useEffect(()=>{void refresh().catch(e=>setError(String(e)));const timer=window.setInterval(()=>void refresh().catch(()=>{}),3000);return()=>window.clearInterval(timer)},[]);
 async function act(fn:()=>Promise<unknown>){setBusy(true);setError('');try{await fn();await refresh()}catch(e){setError(String(e))}finally{setBusy(false)}}
 return <section className="table"><h2>SSH local port forwarding</h2><p className="muted">Listeners bind only to 127.0.0.1. Use 0 for an automatic local port. Forwarding remains active when switching tabs or hosts until stopped or Termigo exits.</p>
 <div className="transfer"><label>Local port<input type="number" min={0} max={65535} value={local} onChange={e=>setLocal(Number(e.target.value))}/></label><label>Destination from SSH server<input value={remote} onChange={e=>setRemote(e.target.value)}/></label><label>Destination port<input type="number" min={1} max={65535} value={port} onChange={e=>setPort(Number(e.target.value))}/></label><button disabled={busy||!ready} onClick={()=>void act(()=>rpc('StartTunnel',host,secret,local,remote,port))}>Start tunnel</button></div>
 {error&&<p className="error">{error}</p>}
 <table><thead><tr><th>Local endpoint</th><th>Remote endpoint</th><th>Actions</th></tr></thead><tbody>{rows.filter(t=>t.hostId===host).map(t=><tr key={t.id}><td>{t.local}</td><td>{t.remote}</td><td><button disabled={busy} onClick={()=>void act(()=>rpc('StopTunnel',t.id))}>Stop</button></td></tr>)}</tbody></table>
 <p className="muted">{rows.length} active tunnels across all hosts.</p></section>
}
