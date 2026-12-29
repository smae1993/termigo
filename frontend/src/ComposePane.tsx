import {useState} from 'react';
import {rpc} from './rpc';
import {StackDesigner} from './StackDesigner';
type Spec={name:string;directory:string;files:string[]};
type Doc={text:string;revision:string};
const initial='services:\n  web:\n    image: nginx:alpine\n    ports:\n      - "8080:80"\n';
export function ComposePane({host,secret,ready,project}:{host:string;secret:string;ready:boolean;project:string}){
 const [name,setName]=useState(project),[dir,setDir]=useState(''),[paths,setPaths]=useState(''),[file,setFile]=useState(''),[doc,setDoc]=useState<Doc|null>(null),[busy,setBusy]=useState(false),[status,setStatus]=useState(''),[error,setError]=useState('');
 const spec=():Spec=>({name,directory:dir,files:paths.split('\n').map(s=>s.trim()).filter(Boolean)});
 async function act(fn:()=>Promise<void>){setBusy(true);setError('');setStatus('');try{await fn()}catch(e){setError(String(e))}finally{setBusy(false)}}
 function operate(op:string){if(['pull','build','deploy','recreate'].includes(op)&&!window.confirm(op+' project '+name+' on this server? This can change running workloads.'))return;void act(async()=>setStatus((await rpc<string>('ComposeOperation',host,secret,spec(),op))||'Completed: '+op))}
 return <section className="table"><h2>Compose workspace</h2><p className="muted">Use an existing project or enter its remote directory and ordered Compose files. The server must already have Docker Compose v2.</p>
 {project&&<button disabled={busy||!ready} onClick={()=>void act(async()=>{const r=await rpc<Spec>('DiscoveredComposeSpec',host,secret,project);setName(r.name);setDir(r.directory);setPaths(r.files.join('\n'));setFile(r.files[0]||'');setDoc(null)})}>Load discovered project paths</button>}
 <div className="transfer"><label>Project name<input disabled={busy} value={name} onChange={e=>setName(e.target.value)}/></label><label>Remote project directory<input disabled={busy} value={dir} placeholder="/opt/myapp" onChange={e=>setDir(e.target.value)}/></label><label className="wide">Absolute Compose file paths (one per line)<textarea disabled={busy} rows={3} value={paths} onChange={e=>setPaths(e.target.value)}/></label></div>
 <div className="actions">{['validate','services','pull','build','deploy','recreate','logs'].map(op=><button key={op} disabled={busy||!ready||!name||!dir||!paths} onClick={()=>operate(op)}>{op}</button>)}</div>
 <h3>Remote YAML / environment file editor</h3><div className="actions"><input disabled={busy} aria-label="Remote file path" value={file} onChange={e=>{setFile(e.target.value);setDoc(null)}}/><button disabled={busy||!ready||!file} onClick={()=>void act(async()=>setDoc(await rpc<Doc>('ReadRemoteFile',host,secret,file)))}>Read file</button><button disabled={busy||!ready||!file} onClick={()=>setDoc({text:initial,revision:''})}>New YAML</button></div>
 <StackDesigner disabled={busy||!file} onGenerate={yaml=>{if(doc?.revision){setError('Choose a new file path before generating a new stack.');return}if(doc&&!window.confirm('Replace current unsaved YAML draft?'))return;setDoc({text:yaml,revision:''})}}/>
 {doc&&<div className="file-editor"><textarea disabled={busy} spellCheck={false} value={doc.text} onChange={e=>setDoc({...doc,text:e.target.value})}/><button disabled={busy||!ready} onClick={()=>{if(window.confirm('Save '+file+' on remote server?'))void act(async()=>{const revision=doc.revision?await rpc<string>('SaveRemoteFile',host,secret,file,doc.revision,doc.text):await rpc<string>('CreateComposeFile',host,secret,file,doc.text);setDoc({...doc,revision});setStatus('Saved. Validate before deploying.')})}}>Save file</button></div>}
 {busy&&<p role="status">Operation running. Long Docker operations may take up to 15 minutes; do not close this view.</p>}{error&&<p className="error">{error}</p>}{status&&<pre className="output">{status}</pre>}
 </section>
}
