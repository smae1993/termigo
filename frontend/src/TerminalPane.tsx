import {useEffect,useRef,useState} from 'react';
import {Terminal} from '@xterm/xterm';
import {FitAddon} from '@xterm/addon-fit';
import '@xterm/xterm/css/xterm.css';
import {rpc} from './rpc';

type Result={data:string;closed:boolean;error:string};
export function TerminalPane({host,password,ready,visible,container,shell="sh"}:{host:string;password:string;ready:boolean;visible:boolean;container?:string;shell?:"sh"|"bash"}){
 const mount=useRef<HTMLDivElement>(null);
 const [active,setActive]=useState(false),[status,setStatus]=useState('Disconnected');
 useEffect(()=>{
  if(!active||!mount.current)return;
  const term=new Terminal({cursorBlink:true,scrollback:3000,fontSize:13,theme:{background:'#10161d',foreground:'#e3e8ef'}});
  const fit=new FitAddon();term.loadAddon(fit);term.open(mount.current);if(mount.current.clientWidth)fit.fit();
  let disposed=false,id='',timer:number|undefined,chain=Promise.resolve();
  const fail=(e:unknown)=>{if(!disposed){setStatus(String(e));setActive(false)}};
  const input=term.onData(data=>{if(id&&!disposed){chain=chain.then(async()=>{if(!disposed)await rpc('WriteTerminal',id,data)}).catch(fail)}});
  let resizeTimer:number|undefined;
  const observer=new ResizeObserver(()=>{if(disposed||!mount.current?.clientWidth)return;fit.fit();window.clearTimeout(resizeTimer);resizeTimer=window.setTimeout(()=>{if(id&&!disposed)rpc('ResizeTerminal',id,term.cols,term.rows).catch(fail)},120)});
  observer.observe(mount.current);
  async function poll(){
   if(disposed||!id)return;
   try{
    const r=await rpc<Result>('ReadTerminal',id);
    if(disposed)return;
    if(r.data)term.write(Uint8Array.from(atob(r.data),c=>c.charCodeAt(0)));
    if(r.closed){setStatus(r.error||'Session ended');setActive(false);return}
    timer=window.setTimeout(poll,80);
   }catch(e){fail(e)}
  }
  setStatus('Connecting…');
  (container?rpc<string>('OpenContainerTerminal',host,password,container,shell,term.cols,term.rows):rpc<string>('OpenTerminal',host,password,term.cols,term.rows)).then(async session=>{
   if(disposed){await rpc('CloseTerminal',session);return}
   id=session;setStatus('Connected');term.focus();await poll();
  }).catch(fail);
  return ()=>{disposed=true;window.clearTimeout(timer);window.clearTimeout(resizeTimer);observer.disconnect();input.dispose();term.dispose();if(id)void rpc('CloseTerminal',id).catch(()=>{})};
 },[active,host,password,container,shell]);
 return <section className="terminal-card"><div className="terminal-toolbar"><span>{status}</span><button disabled={active||!ready||!visible} onClick={()=>setActive(true)}>{container?"Open container shell":"Connect SSH"}</button><button disabled={!active} onClick={()=>{setActive(false);setStatus('Disconnected')}}>Disconnect</button></div><div className="terminal-screen" ref={mount}/>{!active&&<p className="muted">Enter credentials above and connect to open a remote shell.</p>}</section>
}
