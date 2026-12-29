import React,{useEffect,useState} from 'react';
import {createRoot} from 'react-dom/client';
import {rpc} from './rpc';
import {TerminalPane} from './TerminalPane';
import './style.css';

type Host={id:string;name:string;address:string;port:number;user:string;fingerprint:string};
type Container={ID:string;Names:string;Image:string;State:string;Status:string;Ports:string};
type Project={Name:string;Status:string;ConfigFiles:string};
type Tab='terminal'|'containers'|'compose'|'images'|'networks'|'volumes'|'stats';
type ResourceTable={columns:string[];rows:string[][]};
const tabs:Record<Tab,string>={terminal:'SSH terminal',containers:'Containers',compose:'Compose projects',images:'Images',networks:'Networks',volumes:'Volumes',stats:'Resource usage'};
const blank:Host={id:'',name:'',address:'',port:22,user:'root',fingerprint:''};

function App(){
 const [hosts,setHosts]=useState<Host[]>([]),[selected,setSelected]=useState(''),[draft,setDraft]=useState<Host|null>(null);
 const [password,setPassword]=useState(''),[containers,setContainers]=useState<Container[]>([]),[projects,setProjects]=useState<Project[]>([]);
 const [tab,setTab]=useState<Tab>('containers'),[busy,setBusy]=useState(false),[error,setError]=useState(''),[logs,setLogs]=useState<string|null>(null);
 const [loaded,setLoaded]=useState(false);
 const [resources,setResources]=useState<ResourceTable>({columns:[],rows:[]}),[projectFilter,setProjectFilter]=useState(''),[credentialEpoch,setCredentialEpoch]=useState(0);
 const host=hosts.find(h=>h.id===selected);
 async function loadHosts(){setHosts(await rpc<Host[]>('Hosts')||[])}
 useEffect(()=>{loadHosts().catch(e=>setError(String(e)))},[]);
 async function perform(task:()=>Promise<void>){setBusy(true);setError('');try{await task()}catch(e){setError(String(e))}finally{setBusy(false)}}
 function select(id:string){setSelected(id);setPassword('');setCredentialEpoch(v=>v+1);setProjectFilter('');setContainers([]);setProjects([]);setLogs(null);setLoaded(false);setError('')}
 async function refresh(which=tab,filter=projectFilter){if(!selected||which==='terminal')return;setLoaded(false);if(which==='containers')setContainers((filter?await rpc<Container[]>('ProjectContainers',selected,password,filter):await rpc<Container[]>('Containers',selected,password))||[]);else if(which==='compose')setProjects(await rpc<Project[]>('Projects',selected,password)||[]);else setResources(await rpc<ResourceTable>('DockerResources',selected,password,which));setLoaded(true)}
 function action(kind:'Container'|'Project',target:string,verb:string){if(!window.confirm(verb+' '+target+' on '+host?.name+'? This may interrupt workloads.'))return;void perform(async()=>{await rpc(kind+'Action',selected,password,target,verb);await refresh()})}
 return <div className="shell">
 <aside><div className="brand"><span>›_</span> Termigo <small>PREVIEW</small></div><div className="sidehead">SERVERS <button disabled={busy} onClick={()=>setDraft({...blank})}>＋</button></div>
 {hosts.map(h=><button disabled={busy} key={h.id} className={'host '+(selected===h.id?'active':'')} onClick={()=>select(h.id)}><b>{h.name}</b><small>{h.user}@{h.address}:{h.port}</small></button>)}
 {!hosts.length&&<p className="muted">Add your first SSH host.</p>}<footer>Local-first · MIT</footer></aside>
 <main><header><div><h1>{host?.name||'Server workspace'}</h1><p>{host?host.address:'Manage your remote infrastructure from one place.'}</p></div>{host&&<div className="actions"><button disabled={busy} onClick={()=>setDraft({...host})}>Edit</button><button disabled={busy} onClick={()=>{if(window.confirm('Remove this saved host?'))void perform(async()=>{await rpc('DeleteHost',selected);select('');await loadHosts()})}}>Remove</button></div>}</header>
 {error&&<div role="alert" className="error">{error}</div>}
 {!host?<section className="empty"><h2>Connect to your infrastructure</h2><p>SSH terminal and graphical Docker management. No remote agent required.</p><button className="primary" disabled={busy} onClick={()=>setDraft({...blank})}>Add server</button></section>:<>
 <section className="connect"><label>SSH password<input type="password" autoComplete="off" disabled={busy} value={password} onChange={e=>{setPassword(e.target.value);setCredentialEpoch(v=>v+1);setLoaded(false);setLogs(null)}}/></label><button className="primary" disabled={busy||!password||tab==='terminal'} onClick={()=>void perform(()=>refresh())}>{busy?'Working…':'Load Docker'}</button><button disabled={busy} onClick={()=>{setPassword('');setCredentialEpoch(v=>v+1);setContainers([]);setProjects([]);setLoaded(false);setLogs(null)}}>Clear</button><small>Credentials are not saved.</small></section>
 <nav>{(Object.keys(tabs) as Tab[]).map(t=><button disabled={busy} key={t} className={tab===t?'active':''} onClick={()=>{setTab(t);setProjectFilter('');setLoaded(false);setLogs(null);if(password&&t!=='terminal')void perform(()=>refresh(t,''))}}>{tabs[t]}</button>)}<button disabled={busy||!password||tab==='terminal'} onClick={()=>void perform(()=>refresh())}>Refresh</button></nav>
 {tab==='terminal'?<TerminalPane key={selected+':'+credentialEpoch} host={selected} password={password}/>:!loaded?<section className="empty">Load Docker to view remote resources.</section>:tab==='containers'?<section className="table">{projectFilter&&<div className="actions"><b>Compose project: {projectFilter}</b><button disabled={busy} onClick={()=>{setProjectFilter('');void perform(()=>refresh('containers',''))}}>All containers</button></div>}<table><thead><tr><th>Container</th><th>Image</th><th>Status</th><th>Ports</th><th>Actions</th></tr></thead><tbody>{containers.map(c=><tr key={c.ID}><td>{c.Names}</td><td>{c.Image}</td><td><span className={c.State==='running'?'running':''}>{c.Status}</span></td><td>{c.Ports}</td><td className="actions">{['start','stop','restart'].map(v=><button key={v} disabled={busy||!password} onClick={()=>action('Container',c.ID,v)}>{v}</button>)}<button disabled={busy||!password} onClick={()=>void perform(async()=>setLogs(await rpc<string>('ContainerLogs',selected,password,c.ID)))}>Logs</button></td></tr>)}</tbody></table>{!containers.length&&<p className="muted">No containers.</p>}</section>:tab==='compose'?<section className="table"><table><thead><tr><th>Project</th><th>Status</th><th>Compose files</th><th>Actions</th></tr></thead><tbody>{projects.map(p=><tr key={p.Name}><td>{p.Name}</td><td>{p.Status}</td><td>{p.ConfigFiles}</td><td className="actions">{['start','stop','restart'].map(v=><button key={v} disabled={busy||!password} onClick={()=>action('Project',p.Name,v)}>{v}</button>)}<button disabled={busy||!password} onClick={()=>{setTab('containers');setProjectFilter(p.Name);setLogs(null);void perform(()=>refresh('containers',p.Name))}}>Services</button></td></tr>)}</tbody></table>{!projects.length&&<p className="muted">No Compose projects.</p>}</section>:<section className="table"><table><thead><tr>{resources.columns.map(c=><th key={c}>{c}</th>)}</tr></thead><tbody>{resources.rows.map((r,i)=><tr key={i}>{r.map((v,j)=><td key={j}>{v}</td>)}</tr>)}</tbody></table>{!resources.rows.length&&<p className="muted">No resources.</p>}{tab==='stats'&&<p className="muted">Point-in-time snapshot. Refresh to update.</p>}</section>}
 {logs!==null&&<section className="log"><button onClick={()=>setLogs(null)}>Close logs</button><pre>{logs}</pre></section>}</>}
 </main>
 {draft&&<div className="overlay"><form onSubmit={e=>{e.preventDefault();void perform(async()=>{const saved=await rpc<Host>('SaveHost',draft);await loadHosts();select(saved.id);setDraft(null)})}}><h2>{draft.id?'Edit':'Add'} server</h2>{(['name','address','user','fingerprint'] as const).map(k=><label key={k}>{k}<input required value={draft[k]} placeholder={k==='fingerprint'?'SHA256:…':''} onChange={e=>setDraft({...draft,[k]:e.target.value})}/></label>)}<label>Port<input required type="number" min={1} max={65535} value={draft.port} onChange={e=>setDraft({...draft,port:Number(e.target.value)})}/></label><p className="muted">Verify the SSH fingerprint independently before saving. Changing a fingerprint changes the trusted host identity.</p>{error&&<p className="error">{error}</p>}<div className="actions"><button type="button" disabled={busy} onClick={()=>setDraft(null)}>Cancel</button><button className="primary" disabled={busy}>Save</button></div></form></div>}
 </div>
}
createRoot(document.getElementById('root')!).render(<App/>);
