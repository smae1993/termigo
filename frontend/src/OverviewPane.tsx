import {useState} from 'react';
import {rpc} from './rpc';
export function OverviewPane({host,secret,ready}:{host:string;secret:string;ready:boolean}){
 const [output,setOutput]=useState(''),[busy,setBusy]=useState(false),[error,setError]=useState('');
 async function refresh(){setBusy(true);setError('');try{setOutput(await rpc<string>('HostOverview',host,secret))}catch(e){setError(String(e))}finally{setBusy(false)}}
 return <section className="table"><h2>Host overview</h2><button disabled={busy||!ready} onClick={()=>void refresh()}>{busy?'Loading…':'Refresh snapshot'}</button>{error&&<p className="error">{error}</p>}{output&&<pre className="output">{output}</pre>}<p className="muted">Point-in-time Linux server information. No agent required.</p></section>
}
