'use strict';
// Metadata from a single live directory, never a recursive snapshot.
const maintenanceData = (() => {
  const maxBytes=2*1024*1024;
  const encoder=new TextEncoder();
  function validDropName(name, disk = false) {
    if(typeof name!=='string'||!name.length||encoder.encode(name).length>(disk ? 1020 : 120)||(!disk && name.startsWith('.'))||/[. ]$|[\\/:*?"<>|\p{Cc}\p{Cf}]/u.test(name))return false;
    return !/^(con|prn|aux|nul|conin\$|conout\$|com[1-9¹²³]|lpt[1-9¹²³])$/i.test(name.split('.')[0].trim());
  }
  function validUpload(name,size,disk=false){return validDropName(name,disk)&&(disk||/\.(txt|csv|pdf|png|jpe?g)$/i.test(name))&&Number.isSafeInteger(size)&&size>=0&&size<=maxBytes;}
  function validText(text){return typeof text==='string'&&encoder.encode(text).length<=maxBytes&&!/[\p{Cc}]/u.test(text.replace(/[\t\r\n]/g,''));}
  function liveEntries(entries, disk = false){
    if(!Array.isArray(entries)||entries.length>200)throw Error('Некорректный ответ станции');
    const seen=new Set();
    return entries.map(e=>{if(!e||!validDropName(e.name,disk)||typeof e.directory!=='boolean'||!Number.isSafeInteger(e.size)||e.size<0||e.directory&&e.size!==0||typeof e.modified!=='string'||!Number.isFinite(Date.parse(e.modified))||seen.has(e.name))throw Error('Некорректная запись каталога');seen.add(e.name);return {name:e.name,directory:e.directory,size:e.size,modified:e.modified};});
  }
  function filterAgents(agents,members){if(members===null)return agents;if(!Array.isArray(members))throw Error('Некорректный состав группы');const ids=new Set(members);return agents.filter(a=>ids.has(a.id));}
  function filterEntries(entries,search,sort){return entries.filter(e=>e.name.toLocaleLowerCase().includes(search.toLocaleLowerCase())).sort((a,b)=>Number(b.directory)-Number(a.directory)||(sort==='size'?b.size-a.size:sort==='date'?Date.parse(b.modified)-Date.parse(a.modified):0)||a.name.localeCompare(b.name,'ru'));}
  return {liveEntries,filterAgents,validDropName,validUpload,validText,filterEntries};
})();
if(typeof module!=='undefined')module.exports=maintenanceData;
