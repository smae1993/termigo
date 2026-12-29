import {useEffect,useRef,useState} from 'react';
import {rpc} from './rpc';
export function LogsPane({host,secret,container,onClose}:{host:string;secret:string;container:string;onClose:()=>void}){
 const [follow,setFollow]=useState(true),[text,setText]=useState(''),[error,setError]=useState(''),[filter,setFilter]=useState(''),[revision,setRevision]=useState(0);
 const view=useRef<HTMLPreElement>(null);
 useEffect(()=>{
  let stopped=false;let timer:number|undefined;
  async function load(){
   try{const next=await rpc<string>('ContainerLogs',host,secret,container);if(!stopped){setText(next);setError('')}}
   catch(e){if(!stopped){setError(String(e));setFollow(false)}}
   if(!stopped&&follow)timer=window.setTimeout(load,3000)
  }
  void load();return()=>{stopped=true;window.clearTimeout(timer)};
 },[host,secret,container,follow,revision]);
 useEffect(()=>{if(follow&&view.current)view.current.scrollTop=view.current.scrollHeight},[text,follow]);
 return <section className="log"><div className="actions"><b>Container log — latest 200 lines</b><button onClick={()=>setFollow(!follow)}>{follow?'Pause refresh':'Auto refresh'}</button><button onClick={()=>setRevision(v=>v+1)}>Refresh</button><button onClick={onClose}>Close</button><input value={filter} placeholder="Filter log lines" onChange={e=>setFilter(e.target.value)}/></div>{error&&<p className="error">{error}</p>}<pre ref={view}>{text.split('\n').filter(l=>l.toLowerCase().includes(filter.toLowerCase())).join('\n')}</pre><small>Polling snapshots, not a lossless streaming log. Logs may contain secrets.</small></section>
}
