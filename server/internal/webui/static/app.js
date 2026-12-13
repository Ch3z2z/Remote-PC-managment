'use strict';
const $=s=>document.querySelector(s), E=(tag,attrs={},...children)=>{const n=document.createElement(tag);for(const [k,v] of Object.entries(attrs)){if(k==='class')n.className=v;else if(k==='on')Object.entries(v).forEach(([ev,fn])=>n.addEventListener(ev,fn));else if(k==='checked')n.checked=v;else if(v!==undefined&&v!==false)n.setAttribute(k,v===true?'':v)}for(const c of children.flat(Infinity))if(c!==null&&c!==undefined)n.append(c instanceof Node?c:document.createTextNode(String(c)));return n};
const pages=[['overview','◫','Обзор'],['agents','▣','Рабочие станции'],['groups','▦','Группы'],['jobs','◷','Задания'],['templates','▤','Шаблоны'],['alerts','◇','Оповещения'],['applications','▧','Программы','admin'],['files','▱','Файлы','admin'],['users','♙','Пользователи','admin'],['audit','≡','Журнал аудита','admin']];
const pagePath = id => id === 'overview' ? '/' : '/' + id;
const kinds={collect_telemetry:'Сбор телеметрии',health_check:'Проверка состояния',inventory_summary:'Инвентаризация ПО'}, states={online:'В сети',offline:'Не в сети',queued:'В очереди',leased:'Получено',running:'Выполняется',succeeded:'Успешно',failed:'Ошибка',timed_out:'Тайм-аут',cancelled:'Отменено'};let me=null, page='overview', source=null, seq=0, timer=null, filter='', statusFilter='', eventFeed=[], toastTimer;
const date=x=>x?new Date(x).toLocaleString('ru-RU'):'—', short=x=>String(x||'').slice(0,8), pct=x=>Number.isFinite(x)?x.toFixed(1)+'%':'—', admin=()=>me?.role==='admin', operator=()=>['admin','operator'].includes(me?.role);
function notify(msg){$('#toast').textContent=msg;$('#toast').hidden=false;clearTimeout(toastTimer);toastTimer=setTimeout(()=>$('#toast').hidden=true,5000)}
async function apiResponse(path,method='GET',body,extra={}){const res=await fetch('/api/v1'+path,{method,headers:{'X-RMM-Browser':'1',...(body!==undefined?{'Content-Type':'application/json'}:{}),...extra},body:body===undefined?undefined:JSON.stringify(body),credentials:'same-origin'});if(!res.ok){let msg=await res.text();try{msg=JSON.parse(msg).error||msg}catch{}if(res.status===401&&path!=='/auth/login')showLogin();throw Object.assign(new Error(msg||`HTTP ${res.status}`),{status:res.status})}return res}
async function api(path,method='GET',body,extra={}){return (await apiResponse(path,method,body,extra)).json()}
const button=(text,fn,cls='')=>E('button',{class:cls,type:'button',on:{click:async ev=>{const b=ev.currentTarget;b.disabled=true;try{await fn()}catch(e){notify(e.message)}finally{b.disabled=false}}}},text), badge=s=>E('span',{class:'badge '+s},states[s]||s), link=(s,fn)=>button(s,fn,'link'), empty=s=>E('div',{class:'empty'},s), panel=(title,...body)=>E('section',{class:'panel'},E('div',{class:'panel-head'},E('h2',{},title)),...body), toolbar=(...c)=>E('div',{class:'toolbar'},c), pre=x=>E('pre',{class:'result'},JSON.stringify(x,null,2)), metric=(label,value,detail,symbol)=>E('div',{class:'metric'},E('span',{class:'symbol'},symbol),E('small',{},label),E('div',{class:'value'},value),E('small',{},detail));
function table(head,rows){return rows.length?E('div',{class:'table-wrap'},E('table',{},E('thead',{},E('tr',{},head.map(x=>E('th',{},x)))),E('tbody',{},rows.map(row=>E('tr',{},row.map(x=>E('td',{},x))))))):empty('Нет данных для отображения')}
function modal(title,...children){const dialog=$('#modal');dialog.setAttribute('aria-labelledby','modal-title');$('#modal-title').textContent=title;$('#modal-content').replaceChildren(...children);if(!dialog.open)dialog.showModal()}
function close(){if($('#modal').open)$('#modal').close()}
function field(label,name,type='text',value='',opts={}){return E('label',{},label,E('input',{name,type,value,...opts}))}
function selectField(label,name,items){return E('label',{},label,E('select',{name},items.map(([v,t])=>E('option',{value:v},t))))}
function form(fields,submit,text='Сохранить'){const f=E('form',{class:'stack'},fields,E('button',{class:'primary'},text));f.addEventListener('submit',async ev=>{ev.preventDefault();const b=f.querySelector('button.primary');b.disabled=true;try{await submit(new FormData(f));close();notify('Изменения сохранены');render()}catch(e){notify(e.message)}finally{b.disabled=false}});return f}
function showLogin(){clearMaintenance();me=null;seq++;source?.close();source=null;clearTimeout(timer);timer=null;eventFeed=[];$('#shell').hidden=true;$('#login').hidden=false;document.title='Вход — Station';close()}
async function start(){try{me=await api('/auth/me');$('#login').hidden=true;$('#shell').hidden=false;$('#who').replaceChildren(E('strong',{},me.username),E('div',{class:'muted'},me.role));buildNavigation();showLocation();connect()}catch(e){showLogin();if(e.status!==401)$('#login-error').textContent='Сервер недоступен: '+e.message}}
$('#login-form').addEventListener('submit',async e=>{e.preventDefault();const f=new FormData(e.target);$('#login-error').textContent='';try{await api('/auth/login','POST',Object.fromEntries(f));e.target.reset();await start()}catch(e){$('#login-error').textContent=e.message}});
$('#logout').addEventListener('click',async()=>{try{await api('/auth/logout','POST',{});showLogin()}catch(e){notify(e.message)}});$('#refresh').addEventListener('click',()=>render());
function visiblePages() {
  return pages.filter(([, , , role]) => !role || role === me?.role);
}

function buildNavigation() {
  $('#nav').replaceChildren(...visiblePages().map(([id, icon, name]) =>
    E('a', {href: pagePath(id), on: {click: navigate}}, E('span', {'aria-hidden': 'true'}, icon), name)));
}

function navigate(event) {
  if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
  event.preventDefault();
  const path = event.currentTarget.pathname;
  if (path === location.pathname) return;
  history.pushState(null, '', path);
  showLocation();
}

function showLocation() {
  if (!me) return;
  const current = visiblePages().find(([id]) => pagePath(id) === location.pathname);
  const [id, , name] = current || pages[0];
  if (!current) history.replaceState(null, '', pagePath(id));

  close();
  page = id;
  filter = '';
  statusFilter = '';
  for (const anchor of $('#nav').querySelectorAll('a')) {
    const active = anchor.pathname === pagePath(page);
    anchor.classList.toggle('active', active);
    if (active) anchor.setAttribute('aria-current', 'page');
    else anchor.removeAttribute('aria-current');
  }
  document.title = name + ' — Station';
  $('#page-title').textContent = name;
  $('#crumb').textContent = name.toUpperCase();
  render();
}

window.addEventListener('popstate', showLocation);
function connect(){source?.close();source=new EventSource('/api/v1/events');const indicator=$('#connection');source.onopen=()=>{indicator.className='connection live';indicator.replaceChildren(E('i'),' В реальном времени');schedule()};source.onerror=()=>{indicator.className='connection';indicator.replaceChildren(E('i'),' Переподключение');api('/auth/me').catch(()=>{});};source.addEventListener('resync',schedule);source.onmessage=ev=>{try{const x=JSON.parse(ev.data);if(x.type!=='telemetry.updated'){eventFeed.unshift(x);eventFeed=eventFeed.slice(0,30)}if((page==='agents'||page==='overview')||x.type.startsWith('job.')&&page==='jobs'||x.type.startsWith('alert.')&&page==='alerts'||x.type.startsWith('group.')&&page==='groups')schedule()}catch{}}}
function schedule(){if(timer)return;timer=setTimeout(()=>{timer=null;if(me&&page!=='files'&&!$('#modal').open)render(true)},2000)}
async function render(quiet=false){const token=++seq,p=page;const content=$('#content');if(!quiet)content.replaceChildren(empty('Загрузка…'));try{const n=await views[p]();if(token===seq){content.replaceChildren(n);$('#notice').hidden=true}}catch(e){if(token===seq){$('#notice').textContent=e.message;$('#notice').hidden=false;if(!quiet)content.replaceChildren(empty('Не удалось загрузить данные'))}}}
const views={};
views.overview=async()=>{const [o,a,j]=await Promise.all([api('/overview'),api('/agents/'),api('/jobs')]);const online=a.filter(x=>x.status==='online').length;return E('div',{},E('div',{class:'grid'},metric('Рабочие станции',o.agents,`${online} в сети среди загруженных`,'▣'),metric('Задания в очереди',o.queued,`${o.running} выполняются`,'◷'),metric('Успешные операции',o.succeeded,`${o.failed} ошибок`,'✓'),metric('Оповещения',o.alerts,'Требуют внимания','◇')),E('div',{class:'two'},panel('Состояние инфраструктуры',E('p',{},`${online} / ${a.length} доступно`),E('progress',{value:online,max:Math.max(a.length,1),'aria-label':'Доступные станции'}),table(['Станция','Статус','Последний контакт'],a.slice(0,7).map(x=>[link(x.hostname,()=>agentDetails(x.id)),badge(x.status),date(x.last_seen)]))),panel('Лента событий',eventFeed.length?E('div',{},eventFeed.slice(0,8).map(x=>E('div',{class:'event'},E('strong',{},x.type),E('div',{class:'muted'},short(x.id),' · ',date(x.at))))):empty('Новые события появятся здесь'))),panel('Последние задания',table(['Задание','Создано','Запуск'],j.slice(0,8).map(x=>[link(kinds[x.kind]||x.kind,()=>jobDetails(x.id)),date(x.created_at),date(x.run_at)]))))};
views.agents=async()=>{const a=await api('/agents/');const body=E('div');const search=E('input',{placeholder:'Поиск по имени или ID',value:filter,'aria-label':'Поиск'}),sel=E('select',{'aria-label':'Статус'},[['','Все статусы'],['online','В сети'],['offline','Не в сети']].map(([v,t])=>E('option',{value:v},t)));sel.value=statusFilter;function update(){const list=a.filter(x=>(!statusFilter||x.status===statusFilter)&&`${x.hostname} ${x.id}`.toLowerCase().includes(filter.toLowerCase()));body.replaceChildren(table(['Имя станции','Статус','Протокол','Последний контакт','Действия'],list.map(x=>[link(x.hostname,()=>agentDetails(x.id)),badge(x.status),'v'+x.protocol_version,date(x.last_seen),E('div',{class:'actions'},operator()?button('Задание',()=>jobForm([x.id])):null,admin()?button('Отключить',async()=>{if(confirm('Отключить '+x.hostname+'?')){await api('/agents/'+x.id,'DELETE');render()}},'danger'):null)])))}search.addEventListener('input',()=>{filter=search.value;update()});sel.addEventListener('change',()=>{statusFilter=sel.value;update()});update();return E('div',{},toolbar(search,sel,E('span',{class:'spacer'}),operator()?button('Новое задание',()=>jobForm(),'primary'):null,admin()?button('Подключить агента',enroll):null),panel(`Рабочие станции · ${a.length}`,body))};
function enroll() {
  const platforms = [
    {target: 'windows-amd64', label: 'Windows', icon: 'windows'},
    {target: 'linux-amd64', label: 'Linux', icon: 'terminal'},
  ];
  const submit = E('button', {class: 'primary'}, 'Скачать ZIP');
  const status = E('p', {class: 'enrollment-status', role: 'status', hidden: true});
  const options = platforms.map(({target, label, icon}, index) =>
    E('label', {class: 'enrollment-option'},
      E('input', {type: 'radio', name: 'platform', value: target, checked: index === 0}),
      E('span', {class: 'enrollment-option-face'},
        E('span', {class: 'enrollment-icon ' + icon, 'aria-hidden': 'true'}, icon === 'terminal' ? '>_' : null),
        E('span', {}, E('strong', {}, label), E('small', {}, 'x64')))));
  const choices = E('fieldset', {class: 'enrollment-platforms'},
    E('legend', {}, 'Операционная система станции'),
    E('div', {class: 'enrollment-options'}, options));
  const form = E('form', {class: 'enrollment'},
    E('p', {class: 'enrollment-intro'}, 'Скачайте архив, распакуйте его и запустите агент на станции. Настройки уже будут внутри.'),
    choices,
    E('dl', {class: 'enrollment-ticket'},
      E('div', {}, E('dt', {}, 'Адрес панели'), E('dd', {}, location.host)),
      E('div', {}, E('dt', {}, 'Одноразовый токен'), E('dd', {}, 'Действует 10 минут'))),
    E('div', {class: 'enrollment-download'}, submit, status));

  form.addEventListener('submit', async event => {
    event.preventDefault();
    const target = new FormData(form).get('platform');
    if (!platforms.some(platform => platform.target === target) || submit.disabled) return;
    choices.disabled = true;
    submit.disabled = true;
    submit.textContent = 'Готовим архив…';
    status.hidden = true;
    status.classList.remove('error');
    try {
      const response = await apiResponse('/agent-bundles/' + target, 'POST', {});
      if (!response.headers.get('Content-Type')?.startsWith('application/zip')) {
        throw new Error('Сервер не вернул ZIP-архив.');
      }
      const url = URL.createObjectURL(await response.blob());
      const download = E('a', {href: url, download: 'station-agent-' + target + '.zip'});
      document.body.append(download);
      download.click();
      download.remove();
      setTimeout(() => URL.revokeObjectURL(url), 30000);
      status.textContent = 'Архив отправлен на скачивание.';
    } catch (error) {
      status.classList.add('error');
      status.textContent = error.status === 404 ? 'На сервере нет сборки для этой платформы.' : 'Скачивание не началось. Попробуйте ещё раз.';
    } finally {
      submit.textContent = 'Скачать ZIP';
      submit.disabled = false;
      choices.disabled = false;
      status.hidden = false;
    }
  });
  modal('Регистрация агента', form);
}
async function agentDetails(id){const [a,t,h,inv]=await Promise.all([api('/agents/'+id),api('/agents/'+id+'/telemetry/latest').catch(e=>e.status===404?null:Promise.reject(e)),api('/agents/'+id+'/telemetry/history?hours=24'),api('/agents/'+id+'/inventory')]);modal(a.hostname,E('div',{class:'actions'},badge(a.status),E('small',{},'Протокол v'+a.protocol_version),operator()?button('Новое задание',()=>jobForm([id])):null),E('div',{class:'grid'},metric('CPU',pct(t?.cpu_usage),'Последнее измерение',''),metric('RAM',pct(t?.mem_usage),'Последнее измерение',''),metric('Диск',t?`${t.disk_free_gb.toFixed(1)} GB`:'—',t?`из ${t.disk_total_gb.toFixed(1)} GB`:'',''),metric('Обновлено',t?new Date(t.received_at).toLocaleTimeString('ru-RU'):'—',date(t?.received_at),'')),panel('История CPU / RAM · 24 часа',chart(h)),panel('Инвентаризация',inv?E('div',{},E('small',{},date(inv.at)),pre(inv.result)):empty('Выполните задание инвентаризации')),panel('Информация о системе',pre(a.os_info)))}
function chart(h){if(!h.length)return empty('Нет телеметрии');const data=h.slice().reverse(),ns='http://www.w3.org/2000/svg',svg=document.createElementNS(ns,'svg');svg.setAttribute('viewBox','0 0 600 180');svg.setAttribute('class','chart');const add=(tag,attr,txt)=>{const n=document.createElementNS(ns,tag);Object.entries(attr).forEach(([k,v])=>n.setAttribute(k,v));if(txt)n.textContent=txt;svg.append(n)};for(const y of [0,25,50,75,100]){const p=155-y*1.35;add('line',{x1:35,x2:590,y1:p,y2:p,stroke:'#354459'});add('text',{x:3,y:p+4},y+'%')}const x=i=>35+i*555/Math.max(1,data.length-1);for(const [k,c] of [['cpu_usage','#79e0d1'],['mem_usage','#8eb8ff']]){add('path',{d:data.map((v,i)=>`${i?'L':'M'}${x(i)} ${155-v[k]*1.35}`).join(' '),stroke:c});if(data.length===1)add('circle',{cx:x(0),cy:155-data[0][k]*1.35,r:3,fill:c})}return E('div',{},svg,E('div',{class:'legend'},E('b',{},'— CPU'),E('b',{},'— RAM')),E('small',{},date(data[0].received_at),' — ',date(data.at(-1).received_at)))}
views.groups=async()=>{const g=await api('/groups');return E('div',{},toolbar(E('span',{class:'spacer'}),admin()?button('Создать группу',()=>modal('Новая группа',form([field('Название','name','text','',{required:true,maxlength:100})],f=>api('/groups','POST',Object.fromEntries(f)))),'primary'):null),panel('Группы',table(['Название','Действия'],g.map(x=>[link(x.name,()=>groupDetails(x)),E('div',{class:'actions'},operator()?button('Задание',()=>jobForm([], [x.id])):null,admin()?button('Переименовать',()=>modal('Переименовать',form([field('Название','name','text',x.name,{required:true})],f=>api('/groups/'+x.id,'PATCH',Object.fromEntries(f))))):null,admin()?button('Удалить',async()=>{if(confirm('Удалить группу?')){await api('/groups/'+x.id,'DELETE');render()}},'danger'):null)]))))};
async function groupDetails(g){const [a,m]=await Promise.all([api('/agents/'),api('/groups/'+g.id+'/members')]);modal(g.name,table(['Станция','Статус','Участие'],a.map(x=>[x.hostname,badge(x.status),admin()?button(m.includes(x.id)?'Удалить':'Добавить',async()=>{await api('/groups/'+g.id+'/agents/'+x.id,m.includes(x.id)?'DELETE':'PUT');await groupDetails(g)}):m.includes(x.id)?'Да':'Нет']))) }
views.jobs=async()=>{const j=await api('/jobs');return E('div',{},toolbar(E('span',{class:'spacer'}),operator()?button('Создать задание',()=>jobForm(),'primary'):null),panel('Последние 100 заданий',table(['Тип','ID','Запланировано','Создано','Действия'],j.map(x=>[link(kinds[x.kind]||x.kind,()=>jobDetails(x.id)),short(x.id),date(x.run_at),date(x.created_at),admin()?button('Отменить очередь',async()=>{if(confirm('Отменить ожидающие цели?')){await api('/jobs/'+x.id+'/cancel','POST',{});render()}}):null]))))};
async function jobForm(aids=[],gids=[],kind='health_check'){const [a,g,t]=await Promise.all([api('/agents/'),api('/groups'),api('/templates')]);const type=selectField('Тип задания','kind',Object.entries(kinds));type.querySelector('select').value=kind;const template=selectField('Шаблон (необязательно)','template',[['','Не выбран'],...t.map(x=>[x.id,x.name])]);template.querySelector('select').addEventListener('change',e=>{const x=t.find(x=>x.id===e.target.value);if(x)type.querySelector('select').value=x.kind});const check=(items,name,chosen,label)=>E('div',{},E('p',{class:'muted'},label),E('div',{class:'checklist'},items.length?items.map(x=>E('label',{},E('input',{type:'checkbox',name,value:x.id,checked:chosen.includes(x.id)}),x.hostname||x.name)):empty('Нет доступных целей')));modal('Новое задание',form([template,type,field('Запустить в (пусто — сейчас)','run_at','datetime-local'),check(a.filter(x=>x.protocol_version>=2),'agents',aids,'Рабочие станции v2'),check(g,'groups',gids,'Группы')],async f=>{const body={kind:f.get('kind'),agent_ids:f.getAll('agents'),group_ids:f.getAll('groups')};if(!body.agent_ids.length&&!body.group_ids.length)throw Error('Выберите цели');if(f.get('run_at'))body.run_at=new Date(f.get('run_at')).toISOString();await api('/jobs','POST',body,{'Idempotency-Key':crypto.randomUUID?.()||Array.from(crypto.getRandomValues(new Uint8Array(16)),x=>x.toString(16).padStart(2,'0')).join('')})},'Создать задание'))}
async function jobDetails(id){const [j,h,a]=await Promise.all([api('/jobs/'+id),api('/jobs/'+id+'/history'),api('/agents/')]);const hosts=Object.fromEntries(a.map(x=>[x.id,x.hostname]));modal(kinds[j.kind]||j.kind,E('p',{class:'muted'},'Запуск: '+date(j.run_at)),table(['Станция','Статус','Попытка','Результат'],j.targets.map(t=>[hosts[t.agent_id]||short(t.agent_id),badge(t.state),t.attempt,t.result?button('Показать',()=>modal('Результат',pre(t.result),button('Назад',()=>jobDetails(id)))):'—'])),panel('История состояний',table(['Цель','Статус','Время'],h.map(x=>[short(x.target_id),badge(x.state),date(x.changed_at)]))),button('Обновить',()=>jobDetails(id)))}
views.templates=async()=>{const t=await api('/templates');return E('div',{},toolbar(E('span',{class:'spacer'}),operator()?button('Новый шаблон',()=>modal('Новый шаблон',form([field('Название','name','text','',{required:true}),selectField('Операция','kind',Object.entries(kinds))],f=>api('/templates','POST',Object.fromEntries(f)))),'primary'):null),panel('Шаблоны диагностических операций',table(['Название','Операция','Действия'],t.map(x=>[x.name,kinds[x.kind],E('div',{class:'actions'},operator()?button('Использовать',()=>jobForm([],[],x.kind)):null,operator()?button('Удалить',async()=>{if(confirm('Удалить шаблон?')){await api('/templates/'+x.id,'DELETE');render()}},'danger'):null)]))))};
views.alerts=async()=>{const a=await api('/alerts');return panel('История пороговых оповещений',table(['Станция','Метрика','Значение / порог','Время','Статус'],a.map(x=>[link(x.hostname,()=>agentDetails(x.agent_id)),x.metric.toUpperCase(),pct(x.value)+' / '+pct(x.threshold),date(x.created_at),x.acknowledged_at?'Принято '+date(x.acknowledged_at):operator()?button('Принять',async()=>{await api('/alerts/'+x.id+'/ack','POST',{});render()}):'Новое']))) };
views.users=async()=>{const u=await api('/users');return E('div',{},toolbar(E('span',{class:'spacer'}),button('Добавить пользователя',()=>modal('Новый пользователь',form([field('Имя','username','text','',{required:true}),field('Пароль (14–72 символа ASCII)','password','password','',{required:true,minlength:14,maxlength:72}),selectField('Роль','role',[['viewer','Наблюдатель'],['operator','Оператор'],['admin','Администратор']])],f=>api('/users','POST',Object.fromEntries(f)))),'primary')),panel('Пользователи и роли',table(['Имя','Роль','Статус','Действия'],u.map(x=>[x.username,x.role,badge(x.active?'online':'offline'),x.active&&x.id!==me.id?button('Отключить',async()=>{if(confirm('Отключить пользователя?')){await api('/users/'+x.id,'DELETE');render()}},'danger'):null]))))};
views.audit=async()=>{const a=await api('/audit');return panel('Последние 200 действий',table(['Время','Пользователь / агент','Действие','Объект'],a.map(x=>[date(x.created_at),x.username||short(x.actor),x.action,x.target])))};
// No imported snapshots: each directory is requested live from the selected agent.
let fileState={};
function clearMaintenance(){fileState={};}
function humanSize(n){if(n<1024)return n+' Б';if(n<1048576)return (n/1024).toFixed(1)+' КиБ';if(n<1073741824)return (n/1048576).toFixed(1)+' МиБ';return (n/1073741824).toFixed(1)+' ГиБ'}
views.files=async()=>{
  if(!admin())return empty('Требуются права администратора');
  const actor=me.id,agents=await api('/agents/');
  if(!admin()||me?.id!==actor||page!=='files')return empty('');
  const state=fileState,view=Symbol('file-view');state.view=view;
  const active=()=>admin()&&me?.id===actor&&page==='files'&&fileState===state&&state.view===view;
  const station=E('select',{'aria-label':'Рабочая станция'},E('option',{value:''},'Выберите агента'),...agents.slice().sort((a,b)=>Number(b.status==='online')-Number(a.status==='online')||a.hostname.localeCompare(b.hostname)).map(a=>E('option',{value:a.id},a.hostname+' · '+(states[a.status]||a.status))));
  const folders=[['StationShare','StationShare'],['Documents','Документы'],['Desktop','Рабочий стол'],['Downloads','Загрузки'],['Pictures','Изображения'],['Music','Музыка'],['Videos','Видео']];
  const folder=E('select',{'aria-label':'Папка',disabled:true},E('option',{value:''},'Выберите папку'),...folders.map(([id,label])=>E('option',{value:id},label)));
  const body=E('div',{class:'file-body'}),label=E('div',{class:'file-path','aria-label':'Текущий каталог'}),status=E('p',{class:'file-status muted',role:'status'});
  const picker=E('input',{type:'file',accept:'.txt,.csv,.pdf,.png,.jpg,.jpeg',multiple:true,hidden:true,'aria-label':'Отправить файлы'});
  const upload=E('button',{type:'button',class:'primary',hidden:true,on:{click:()=>picker.click()}},'Загрузить');
  const area=E('div',{class:'file-area'},body),hint=E('p',{class:'file-hint muted',hidden:true},'Перетащите TXT, CSV, PDF, PNG или JPEG до 512 КиБ');
  let generation=0,copying=false,ready=false,entries=[],truncated=false,uploadAllowed=false,rootName='Разрешённая папка';
  function controls(){station.disabled=copying;folder.disabled=copying||!state.agent;upload.hidden=!ready||!uploadAllowed;upload.disabled=copying;picker.disabled=!ready||!uploadAllowed||copying;hint.hidden=!ready||!uploadAllowed;area.classList.toggle('can-drop',ready&&uploadAllowed&&!copying);}
  function dest(){return (agents.find(a=>a.id===state.agent)?.hostname||'Станция')+' / '+rootName+(state.path?'/'+state.path:'');}
  function navigateFolder(path){if(copying||!active())return;state.path=path;return refresh();}
  function pathLabel(){
    const parts=(state.path||'').split('/').filter(Boolean);
    if(!state.agent||!state.folder){label.replaceChildren();label.hidden=true;return;}
    label.hidden=false;
    label.replaceChildren(link(rootName,()=>navigateFolder('')),...parts.flatMap((part,i)=>[E('span',{class:'muted','aria-hidden':'true'},'/'),link(part,()=>navigateFolder(parts.slice(0,i+1).join('/')))]));
  }
  function draw(){
    pathLabel();controls();if(!ready)return;
    const items=maintenanceData.filterEntries(entries,'','name');
    const rows=items.map(e=>[e.directory?link('▸ '+e.name,()=>navigateFolder([state.path,e.name].filter(Boolean).join('/'))):E('span',{title:e.name},'▪ '+e.name),e.directory?'—':humanSize(e.size),date(e.modified)]);
    if(state.path)rows.unshift([link('↰ ..',()=>navigateFolder(state.path.split('/').slice(0,-1).join('/'))),'','']);
    body.replaceChildren(rows.length?table(['Имя','Размер','Изменён'],rows):empty('Папка пуста'),E('small',{},items.length+' записей'+(truncated?' · показаны первые 200 записей каталога':'')));
  }
  async function refresh(){
    if(copying||!active())return;const token=++generation,id=state.agent,scope=state.folder,path=state.path||'';
    ready=false;uploadAllowed=false;entries=[];pathLabel();controls();
    if(!id){body.replaceChildren(empty(agents.length?'Выберите агента':'Нет зарегистрированных станций'));status.textContent='';return;}
    if(!scope){body.replaceChildren(empty('Выберите папку для запроса доступа'));status.textContent='';return;}
    body.replaceChildren(empty('Загрузка каталога… Если потребуется, подтвердите доступ в окне на рабочей станции.'));status.textContent='';
    try{
      const data=await api('/agents/'+encodeURIComponent(id)+'/share/list','POST',{folder:scope,path});
      if(!active()||token!==generation)return;
      rootName=maintenanceData.validDropName(data.root_name)?data.root_name:'StationShare';entries=maintenanceData.liveEntries(data.entries||[]);truncated=!!data.truncated;uploadAllowed=data.upload_allowed===true;ready=true;
      status.textContent=uploadAllowed?'':'Только просмотр · загрузка разрешена только в StationShare';draw();
    }catch(e){if(!active()||token!==generation)return;body.replaceChildren(empty(e.message));status.textContent='';controls();}
  }
  if(!agents.some(a=>a.id===state.agent)){state.agent='';state.folder='';state.path='';}
  station.value=state.agent||'';
  if(!folders.some(([id])=>id===state.folder))state.folder='';
  folder.value=state.folder||'';
  station.addEventListener('change',()=>{if(copying)return;state.agent=station.value;state.folder='';folder.value='';state.path='';rootName='Разрешённая папка';refresh()});
  folder.addEventListener('change',()=>{if(copying)return;state.folder=folder.value;state.path='';rootName='Разрешённая папка';refresh()});
  async function copyFiles(files){
    if(!active()||!ready||!uploadAllowed||copying||!files.length)return;
    if(files.length>5)throw Error('Не более пяти файлов за операцию');
    const id=state.agent,scope=state.folder,path=state.path||'',destination=dest(),prepared=[];
    for(const file of files){if(!maintenanceData.validUpload(file.name,file.size))throw Error('Разрешены TXT, CSV, PDF, PNG и JPEG до 512 КиБ: '+file.name);prepared.push(file);}
    if(!active()||!ready||!uploadAllowed||copying||state.agent!==id||state.folder!==scope||(state.path||'')!==path)return;
    if(!confirm('Отправить '+prepared.length+' файл(ов) в '+destination+'? Существующие файлы не будут заменены.'))return;
    copying=true;controls();let done=0;
    try{for(const file of prepared){if(!active())break;status.textContent='Ожидается подтверждение на станции: '+file.name;const bytes=new Uint8Array(await file.arrayBuffer());if(bytes.length!==file.size||!maintenanceData.validUpload(file.name,bytes.length))throw Error('Файл изменился или превышает лимит');const chunks=[];for(let i=0;i<bytes.length;i+=8192)chunks.push(String.fromCharCode(...bytes.subarray(i,i+8192)));if(!active())break;const result=await api('/agents/'+encodeURIComponent(id)+'/share/upload','POST',{folder:scope,path,name:file.name,content:btoa(chunks.join(''))});if(!result.stored)throw Error('Станция не подтвердила запись');done++;status.textContent='Отправлено: '+done+' / '+prepared.length;}if(active())notify('Станция подтвердила запись: '+done+' файл(ов)');}
    catch(e){if(active())notify('Подтверждено: '+done+'. '+e.message)}finally{copying=false;if(active()){controls();await refresh()}}
  }
  area.addEventListener('dragover',e=>{e.preventDefault();const allowed=ready&&uploadAllowed&&!copying;if(e.dataTransfer)e.dataTransfer.dropEffect=allowed?'copy':'none';area.classList.toggle('drag-over',allowed)});
  area.addEventListener('dragleave',e=>{if(!area.contains(e.relatedTarget))area.classList.remove('drag-over')});
  area.addEventListener('drop',e=>{e.preventDefault();area.classList.remove('drag-over');copyFiles([...e.dataTransfer.files]).catch(x=>notify(x.message))});
  picker.addEventListener('change',async()=>{try{await copyFiles([...picker.files])}catch(e){notify(e.message)}finally{picker.value=''}});
  refresh();
  return E('section',{class:'panel file-manager'},E('div',{class:'file-toolbar'},station,folder,upload,picker),label,area,hint,status);
};
views.applications=async()=>{
  if(!admin())return empty('Требуются права администратора');
  const agents=await api('/agents/'),body=E('div'),select=E('select',{'aria-label':'Рабочая станция'},agents.map(a=>E('option',{value:a.id},a.hostname)));
  let request=0;async function load(){const token=++request,id=select.value;if(!id){body.replaceChildren(empty('Нет станций'));return;}body.replaceChildren(empty('Загрузка…'));try{const inv=await api('/agents/'+encodeURIComponent(id)+'/inventory');if(token!==request)return;const items=Array.isArray(inv?.result?.items)?inv.result.items:[];const search=E('input',{placeholder:'Поиск установленного ПО','aria-label':'Поиск ПО'}),list=E('div');function draw(){list.replaceChildren(table(['Программа'],items.filter(x=>String(x).toLocaleLowerCase().includes(search.value.toLocaleLowerCase())).map(x=>[String(x)])))}search.addEventListener('input',draw);draw();body.replaceChildren(E('p',{class:'muted'},'Инвентаризация: '+date(inv?.at)),button('Запросить инвентаризацию',()=>jobForm([id],[],'inventory_summary'),'primary'),search,list);}catch(e){if(token===request)body.replaceChildren(empty(e.message));}}
  select.addEventListener('change',load);await load();return E('div',{},panel('Установленное программное обеспечение',select,body),panel('Локальное управление программами',E('p',{},'station-local apps — отдельная интерактивная утилита на рабочей станции. Запуск разрешён только по локальному списку, закрытие — только для процессов, запущенных этой сессией, после подтверждения. Удалённых кнопок запуска и завершения произвольных процессов нет.'),E('pre',{class:'result'},'station-local apps -catalog apps.json\nlist\nopen editor\nclose editor')));
};
start();
