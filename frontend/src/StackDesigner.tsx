import {useState} from 'react';
type Entry={id:number;name:string;image:string;ports:string;environment:string;volumes:string;restart:string};
const fresh=(id:number):Entry=>({id,name:'service'+id,image:'',ports:'',environment:'',volumes:'',restart:'unless-stopped'});
const lines=(text:string)=>text.split('\n').map(s=>s.trim()).filter(Boolean);
const q=(v:string)=>JSON.stringify(v);
function generate(entries:Entry[]):string{
 const seen=new Set<string>();
 const result=['services:'];
 for(const e of entries){
  if(!/^[a-zA-Z0-9][a-zA-Z0-9_.-]*$/.test(e.name)||seen.has(e.name))throw Error('Use unique valid service names.');
  if(!e.image.trim())throw Error('Each service requires an image reference.');
  seen.add(e.name);result.push('  '+q(e.name)+':','    image: '+q(e.image.trim()),'    restart: '+q(e.restart));
  for(const [key,value] of [['ports',e.ports],['environment',e.environment],['volumes',e.volumes]]){
   const list=lines(value);if(!list.length)continue;
   if(key==='environment'&&list.some(x=>!x.includes('=')))throw Error('Environment entries must use KEY=value.');
   result.push('    '+key+':',...list.map(v=>'      - '+q(v)));
  }
 }
 return result.join('\n')+'\n';
}
export function StackDesigner({onGenerate,disabled}:{onGenerate:(yaml:string)=>void;disabled:boolean}){
 const [entries,setEntries]=useState<Entry[]>([{...fresh(1),name:'web',image:'nginx:alpine',ports:'127.0.0.1:8080:80'}]),[next,setNext]=useState(2),[error,setError]=useState('');
 function change(id:number,field:keyof Omit<Entry,'id'>,value:string){setEntries(prev=>prev.map(x=>x.id===id?{...x,[field]:value}:x))}
 return <details className="designer"><summary>Visual stack builder</summary><p className="muted">Generate a new YAML draft from images, ports, bind mounts and environment entries. This does not parse or overwrite existing Compose definitions. Review named volume declarations, networks and any exposed ports before deploying.</p>
 {entries.map(e=><fieldset key={e.id} disabled={disabled}><legend>{e.name||'Service'}</legend><div className="transfer"><label>Service name<input value={e.name} onChange={v=>change(e.id,'name',v.target.value)}/></label><label>Image<input value={e.image} onChange={v=>change(e.id,'image',v.target.value)}/></label><label>Port mappings<textarea rows={2} placeholder="127.0.0.1:8080:80" value={e.ports} onChange={v=>change(e.id,'ports',v.target.value)}/></label><label>Environment<textarea rows={2} placeholder="APP_ENV=production" value={e.environment} onChange={v=>change(e.id,'environment',v.target.value)}/></label><label>Volume mounts<textarea rows={2} placeholder="./data:/data" value={e.volumes} onChange={v=>change(e.id,'volumes',v.target.value)}/></label><label>Restart policy<select value={e.restart} onChange={v=>change(e.id,'restart',v.target.value)}>{['no','always','on-failure','unless-stopped'].map(p=><option key={p}>{p}</option>)}</select></label></div><button disabled={entries.length<=1} onClick={()=>setEntries(prev=>prev.filter(x=>x.id!==e.id))}>Remove service</button></fieldset>)}
 {error&&<p className="error">{error}</p>}<div className="actions"><button disabled={disabled||entries.length>=20} onClick={()=>{setEntries([...entries,fresh(next)]);setNext(next+1)}}>Add service</button><button disabled={disabled} onClick={()=>{try{onGenerate(generate(entries));setError('')}catch(e){setError(String(e))}}}>Generate YAML draft</button></div></details>
}
