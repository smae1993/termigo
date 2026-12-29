import {useState} from 'react';
import {TerminalPane} from './TerminalPane';

export function TerminalWorkspace({host,password,ready,visible}:{host:string;password:string;ready:boolean;visible:boolean}){
 const [tabs,setTabs]=useState([1]),[current,setCurrent]=useState(1),[next,setNext]=useState(2);
 function remove(id:number){const rest=tabs.filter(t=>t!==id);setTabs(rest);if(id===current)setCurrent(rest[0]||0)}
 return <div hidden={!visible}><div className="actions">{tabs.map(t=><span className="terminal-tab" key={t}><button className={current===t?'active':''} onClick={()=>setCurrent(t)}>Terminal {t}</button><button aria-label={'Close terminal '+t} onClick={()=>remove(t)}>×</button></span>)}<button disabled={tabs.length>=8} onClick={()=>{setTabs([...tabs,next]);setCurrent(next);setNext(next+1)}}>＋ New terminal</button></div>{tabs.map(t=><div hidden={current!==t} key={t}><TerminalPane host={host} password={password} ready={ready} visible={visible&&current===t}/></div>)}</div>
}
