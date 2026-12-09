export interface Env { PER_STORE: DurableObjectNamespace; PER_ADAPTER_TOKEN: string; }
function equalSecret(a:string,b:string):boolean{if(a.length!==b.length)return false;let d=0;for(let i=0;i<a.length;i++)d|=a.charCodeAt(i)^b.charCodeAt(i);return d===0;}
export default {async fetch(request:Request,env:Env):Promise<Response>{
 const auth=request.headers.get("Authorization")??"";
 if(!equalSecret(auth,"Bearer "+env.PER_ADAPTER_TOKEN))return new Response("unauthorized",{status:401});
 const parts=new URL(request.url).pathname.split("/").filter(Boolean);
 if(parts.length<3||parts[0]!=="v1")return new Response("not found",{status:404});
 const namespace=parts[1];if(!/^[a-zA-Z0-9._:-]{1,128}$/.test(namespace))return new Response("invalid namespace",{status:400});
 const id=env.PER_STORE.idFromName(namespace);return env.PER_STORE.get(id).fetch(request);
}};
export class PERStore {
 private readonly sql:SqlStorage;
 constructor(private readonly ctx:DurableObjectState){this.sql=ctx.storage.sql;this.sql.exec("CREATE TABLE IF NOT EXISTS per_kv (key TEXT PRIMARY KEY NOT NULL, value BLOB NOT NULL)");}
 async fetch(request:Request):Promise<Response>{
  const url=new URL(request.url),route=url.pathname.split("/").filter(Boolean).pop()??"";
  try{
   if(request.method==="GET"&&route==="get"){
    const key=url.searchParams.get("key");if(key===null)return new Response("missing key",{status:400});
    const row=this.sql.exec<{value:ArrayBuffer}>("SELECT value FROM per_kv WHERE key=?",key).toArray()[0];
    if(!row)return new Response("not found",{status:404});return Response.json({value:encode(new Uint8Array(row.value))});
   }
   if(request.method==="GET"&&route==="get-public"){
    const cid=url.searchParams.get("cid");if(!cid)return new Response("missing CID",{status:400});
    let value:Uint8Array|undefined,privateFound=false;
    this.ctx.storage.transactionSync(()=>{
     privateFound=!!this.sql.exec("SELECT key FROM per_kv WHERE key=?",`/ipfs/private/${cid}`).toArray()[0];
     if(!privateFound){const row=this.sql.exec<{value:ArrayBuffer}>("SELECT value FROM per_kv WHERE key=?",`/ipfs/blocks/${cid}`).toArray()[0];if(row)value=new Uint8Array(row.value);}
    });
    if(privateFound)return new Response("private block requires capability exchange",{status:403});
    if(!value)return new Response("not found",{status:404});
    return Response.json({value:encode(value)});
   }
   if(request.method==="GET"&&route==="query"){
    const prefix=url.searchParams.get("prefix")??"";
    const rows=this.sql.exec<{key:string;value:ArrayBuffer}>("SELECT key,value FROM per_kv WHERE substr(key,1,?)=? AND key<>? ORDER BY key",prefix.length,prefix,prefix).toArray();
    return Response.json({entries:rows.map(row=>({key:row.key,value:encode(new Uint8Array(row.value))}))});
   }
   if(request.method==="POST"&&route==="batch"){
    const body=await request.json() as {operations?:Array<{type:string;key:string;value?:string}>;checks?:Array<{key:string;exists:boolean;value?:string}>};
    const operations=body.operations??[],checks=body.checks??[];
    if(!Array.isArray(operations)||operations.length>10000||!Array.isArray(checks)||checks.length>10000)return new Response("invalid batch",{status:400});
    for(const op of operations)if(!op||typeof op.key!=="string"||!op.key.startsWith("/")||(op.type!=="put"&&op.type!=="delete")||(op.type==="put"&&typeof op.value!=="string"))return new Response("invalid operation",{status:400});
    for(const check of checks)if(!check||typeof check.key!=="string"||!check.key.startsWith("/")||typeof check.exists!=="boolean"||(check.exists&&typeof check.value!=="string"))return new Response("invalid condition",{status:400});
    this.ctx.storage.transactionSync(()=>{
     for(const check of checks){
      const row=this.sql.exec<{value:ArrayBuffer}>("SELECT value FROM per_kv WHERE key=?",check.key).toArray()[0];
      const exists=!!row;if(exists!==check.exists||(exists&&encode(new Uint8Array(row!.value))!==check.value))throw new Error("PER_CONDITION_FAILED");
     }
     for(const op of operations){
      if(op.type==="delete")this.sql.exec("DELETE FROM per_kv WHERE key=?",op.key);
      else this.sql.exec("INSERT INTO per_kv(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value",op.key,decode(op.value!));
     }
    });
    return new Response(null,{status:204});
   }
   return new Response("not found",{status:404});
  }catch(error){
   if(error instanceof Error&&error.message==="PER_CONDITION_FAILED")return new Response("conditional commit conflict",{status:409});
   return new Response(error instanceof Error?error.message:"storage error",{status:500});
  }
 }
}
function encode(bytes:Uint8Array):string{let binary="";for(let i=0;i<bytes.length;i+=0x8000)binary+=String.fromCharCode(...bytes.subarray(i,i+0x8000));return btoa(binary);}
function decode(value:string):Uint8Array{const binary=atob(value),bytes=new Uint8Array(binary.length);for(let i=0;i<binary.length;i++)bytes[i]=binary.charCodeAt(i);return bytes;}
