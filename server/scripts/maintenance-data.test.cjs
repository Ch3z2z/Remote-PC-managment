const assert=require('node:assert/strict');
const d=require('../internal/webui/static/maintenance-data.js');
const now='2026-12-13T12:00:00Z';
const dir={name:'Documents',directory:true,size:0,modified:now};
const file={name:'report.txt',directory:false,size:120,modified:now};
const entries=d.liveEntries([file,dir]);
assert.equal(d.filterEntries(entries,'','name')[0].name,'Documents');
assert.equal(d.filterEntries(entries,'report','size')[0].size,120);
assert.equal(d.filterEntries(entries,'missing','name').length,0);
for(const name of ['../test','/etc/passwd','C:/Users','Documents\\test','a/b','.env','CON .txt','NUL.txt','COM1.exe','file.','']){assert.throws(()=>d.liveEntries([{...file,name}]));assert.equal(d.validDropName(name),false,name);}
assert.throws(()=>d.liveEntries([file,file]));assert.throws(()=>d.liveEntries([{...file,size:-1}]));
assert.deepEqual(d.filterAgents([{id:'a'},{id:'b'}],['b']),[{id:'b'}]);assert.deepEqual(d.filterAgents([{id:'a'}],null),[{id:'a'}]);assert.throws(()=>d.filterAgents([],{}));
assert.equal(d.validUpload('report.txt',2097152),true);assert.equal(d.validUpload('report.txt',2097153),false);for(const ext of ['csv','pdf','png','jpg','jpeg'])assert.equal(d.validUpload('report.'+ext,2097152),true);for(const ext of ['exe','msi','ps1','lnk','zip','html','svg'])assert.equal(d.validUpload('report.'+ext,2),false);assert.equal(d.validText('Тест\n'),true);assert.equal(d.validText('abc\0'),false);assert.equal(d.validText('a'.repeat(2097153)),false);
console.log('Live shared directory UI data tests passed');
