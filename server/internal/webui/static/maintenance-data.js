'use strict';
// Import only metadata. No file contents, agent requests, storage, or upload.
const maintenanceData = (() => {
  const maxEntries = 5000;
  const validPath = p => typeof p === 'string' && p.length > 0 && p.length <= 1024 &&
    !/[\\:\x00-\x1f\x7f]/.test(p) && p.split('/').length <= 32 &&
    p.split('/').every(v => v && v !== '.' && v !== '..');
  const validDate = x => typeof x === 'string' && x.length <= 40 && Number.isFinite(Date.parse(x));
  function snapshot(x) {
    if (!x || x.format !== 'station-files-v1' || typeof x.label !== 'string' || !x.label.trim() || x.label.length > 100 || !validDate(x.created) || !Array.isArray(x.entries) || x.entries.length > maxEntries || typeof x.truncated !== 'boolean') throw Error('Некорректный снимок файлов');
    const entries = new Map();
    for (const e of x.entries) {
      if (!e || !validPath(e.path) || typeof e.directory !== 'boolean' || !Number.isSafeInteger(e.size) || e.size < 0 || !validDate(e.modified) || entries.has(e.path)) throw Error('Некорректная запись снимка');
      entries.set(e.path, {path:e.path, directory:e.directory, size:e.directory?0:e.size, modified:e.modified});
    }
    for (const p of entries.keys()) {
      const pos=p.lastIndexOf('/');
      if (pos>=0 && !entries.get(p.slice(0,pos))?.directory) throw Error('В снимке отсутствует родительский каталог');
    }
    return {label:x.label, created:x.created, entries:[...entries.values()], truncated:x.truncated};
  }
  function fromFiles(files) {
    if (!files.length || files.length>maxEntries) throw Error('Выберите непустой каталог, не более 5000 файлов');
    const entries=new Map();let label='';
    for(const f of files){
      const parts=String(f.webkitRelativePath||'').split('/');
      if(parts.length<2)throw Error('Требуется выбор каталога');
      if(!label)label=parts[0];if(parts[0]!==label)throw Error('Выберите один каталог');
      const modified=new Date(f.lastModified).toISOString();
      for(let i=2;i<parts.length;i++){const path=parts.slice(1,i).join('/');if(!entries.has(path))entries.set(path,{path,directory:true,size:0,modified});}
      const path=parts.slice(1).join('/');if(entries.has(path))throw Error('Повторяющийся путь');entries.set(path,{path,directory:false,size:f.size,modified});
      if(entries.size>maxEntries)throw Error('Слишком много записей; выберите меньший каталог');
    }
    return snapshot({format:'station-files-v1',label,created:new Date().toISOString(),entries:[...entries.values()],truncated:false});
  }
  function audit(x) {
    if(!x || x.format!=='station-patch-audit-v1'||typeof x.id!=='string'||!/^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$/.test(x.id)||typeof x.sha256!=='string'||!/^[0-9a-f]{64}$/.test(x.sha256)||!validDate(x.checked_at)||x.integrity!=='match')throw Error('Некорректный отчёт patchcheck');
    return {id:x.id,sha256:x.sha256,checked_at:x.checked_at};
  }
  function children(s,path,search,sort) {
    const prefix=path?path+'/':'';
    return s.entries.filter(e=>e.path.startsWith(prefix)&&!e.path.slice(prefix.length).includes('/')&&e.path.slice(prefix.length).toLocaleLowerCase().includes(search.toLocaleLowerCase())).sort((a,b)=>Number(b.directory)-Number(a.directory)||(sort==='size'?b.size-a.size:sort==='date'?Date.parse(b.modified)-Date.parse(a.modified):0)||a.path.localeCompare(b.path,'ru'));
  }
  return {snapshot,fromFiles,audit,children};
})();
if(typeof module!=='undefined')module.exports=maintenanceData;
