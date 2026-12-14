'use strict';
const $=s=>document.querySelector(s), E=(tag,attrs={},...children)=>{const n=document.createElement(tag);for(const [k,v] of Object.entries(attrs)){if(k==='class')n.className=v;else if(k==='on')Object.entries(v).forEach(([ev,fn])=>n.addEventListener(ev,fn));else if(k==='checked')n.checked=v;else if(v!==undefined&&v!==false)n.setAttribute(k,v===true?'':v)}for(const c of children.flat(Infinity))if(c!==null&&c!==undefined)n.append(c instanceof Node?c:document.createTextNode(String(c)));return n};
const pages=[['overview','◫','Обзор'],['agents','▣','Рабочие станции'],['groups','▦','Группы'],['jobs','◷','Задания'],['templates','▤','Шаблоны'],['alerts','◇','Оповещения'],['applications','▧','Программы','admin'],['files','▱','Файлы','admin'],['users','♙','Пользователи','admin'],['audit','≡','Журнал аудита','admin']];
const pagePath = id => id === 'overview' ? '/' : '/' + id;
const kinds={collect_telemetry:'Сбор телеметрии',health_check:'Проверка состояния',inventory_summary:'Инвентаризация ПО'}, states={online:'В сети',offline:'Не в сети',queued:'В очереди',leased:'Получено',running:'Выполняется',succeeded:'Успешно',failed:'Ошибка',timed_out:'Тайм-аут',cancelled:'Отменено'};let me=null, page='overview', source=null, seq=0, timer=null, filter='', statusFilter='', eventFeed=[], toastTimer;
const date=x=>x?new Date(x).toLocaleString('ru-RU'):'—', short=x=>String(x||'').slice(0,8), pct=x=>Number.isFinite(x)?x.toFixed(1)+'%':'—', admin=()=>me?.role==='admin', operator=()=>['admin','operator'].includes(me?.role);
const roleNames = {admin: 'Администратор', operator: 'Оператор', viewer: 'Наблюдатель'};
function notify(msg){$('#toast').textContent=msg;$('#toast').hidden=false;clearTimeout(toastTimer);toastTimer=setTimeout(()=>$('#toast').hidden=true,5000)}
async function apiResponse(path, method = 'GET', body, extra = {}) {
  const res = await fetch('/api/v1' + path, {method, credentials: 'same-origin',
    headers: {'X-RMM-Browser': '1', ...(body !== undefined ? {'Content-Type': 'application/json'} : {}), ...extra},
    body: body === undefined ? undefined : JSON.stringify(body)});
  if (!res.ok) {
    let msg = await res.text();
    let code;
    try {
      const error = JSON.parse(msg);
      msg = error.error || msg;
      code = error.code;
    } catch {}
    if (res.status === 401 && path !== '/auth/login') showLogin();
    throw Object.assign(new Error(msg || `HTTP ${res.status}`), {status: res.status, code});
  }
  return res;
}
async function api(path,method='GET',body,extra={}){return (await apiResponse(path,method,body,extra)).json()}
const button=(text,fn,cls='')=>E('button',{class:cls,type:'button',on:{click:async ev=>{const b=ev.currentTarget;b.disabled=true;try{await fn()}catch(e){notify(e.message)}finally{b.disabled=false}}}},text), badge=s=>E('span',{class:'badge '+s},states[s]||s), link=(s,fn)=>button(s,fn,'link'), empty=s=>E('div',{class:'empty'},s), panel=(title,...body)=>E('section',{class:'panel'},E('div',{class:'panel-head'},E('h2',{},title)),...body), toolbar=(...c)=>E('div',{class:'toolbar'},c), pre=x=>E('pre',{class:'result'},JSON.stringify(x,null,2)), metric=(label,value,detail,symbol)=>E('div',{class:'metric'},E('span',{class:'symbol'},symbol),E('small',{},label),E('div',{class:'value'},value),E('small',{},detail));
function table(head,rows){return rows.length?E('div',{class:'table-wrap'},E('table',{},E('thead',{},E('tr',{},head.map(x=>E('th',{},x)))),E('tbody',{},rows.map(row=>E('tr',{},row.map(x=>E('td',{},x))))))):empty('Нет данных для отображения')}
function modal(title,...children){const dialog=$('#modal');dialog.setAttribute('aria-labelledby','modal-title');$('#modal-title').textContent=title;$('#modal-content').replaceChildren(...children);if(!dialog.open)dialog.showModal()}
function close(){if($('#modal').open)$('#modal').close()}
function field(label,name,type='text',value='',opts={}){return E('label',{},label,E('input',{name,type,value,...opts}))}
function selectField(label,name,items){return E('label',{},label,E('select',{name},items.map(([v,t])=>E('option',{value:v},t))))}
function form(fields,submit,text='Сохранить'){const f=E('form',{class:'stack'},fields,E('button',{class:'primary'},text));f.addEventListener('submit',async ev=>{ev.preventDefault();const b=f.querySelector('button.primary');b.disabled=true;try{await submit(new FormData(f));close();notify('Изменения сохранены');render()}catch(e){notify(e.message)}finally{b.disabled=false}});return f}
function showLogin(){clearMaintenance();me=null;seq++;source?.close();source=null;clearTimeout(timer);timer=null;eventFeed=[];$('#shell').hidden=true;$('#login').hidden=false;document.title='Вход — Station';close()}
async function start(){try{me=await api('/auth/me');$('#login').hidden=true;$('#shell').hidden=false;$('#who').replaceChildren(E('strong',{},me.username),E('div',{class:'muted'},roleNames[me.role]||me.role));buildNavigation();showLocation();connect()}catch(e){showLogin();if(e.status!==401)$('#login-error').textContent='Сервер недоступен: '+e.message}}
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
  $('#refresh').hidden = page === 'files' || page === 'applications';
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
let fileState = {};
function clearMaintenance() { fileState = {}; }

function humanSize(bytes) {
  const units = ['Б', 'КиБ', 'МиБ', 'ГиБ', 'ТиБ'];
  let unit = 0;
  while (bytes >= 1024 && unit < units.length - 1) {
    bytes /= 1024;
    unit++;
  }
  return new Intl.NumberFormat('ru', {maximumFractionDigits: unit ? 1 : 0}).format(bytes) + ' ' + units[unit];
}

views.files = async () => {
  if (!admin()) return empty('Требуются права администратора');
  const currentRender = seq;
  const agents = await api('/agents/');
  const state = fileState;
  const active = () => admin() && page === 'files' && seq === currentRender && fileState === state;
  if (!active()) return empty('');

  const folders = [
    ['StationShare', 'Папка обмена StationShare'], ['Documents', 'Документы'],
    ['Desktop', 'Рабочий стол'], ['Downloads', 'Загрузки'], ['Pictures', 'Изображения'],
    ['Music', 'Музыка'], ['Videos', 'Видео']
  ];
  const online = a => a?.status === 'online' && a.protocol_version >= 2;
  const sorted = agents.slice().sort((a, b) => Number(online(b)) - Number(online(a)) || a.hostname.localeCompare(b.hostname, 'ru'));
  const station = E('select', {id: 'file-station', 'aria-label': 'Рабочая станция'}, E('option', {value: ''}, 'Выберите станцию'),
    sorted.map(a => E('option', {value: a.id, disabled: !online(a)}, a.hostname + (online(a) ? '' : ' · недоступна'))));
  station.value = sorted.some(a => a.id === state.agent && online(a)) ? state.agent : '';
  const selected = () => sorted.find(a => a.id === station.value);
  const scope = E('select', {id: 'file-scope', 'aria-label': 'Что открыть'});
  const drive = E('input', {id: 'file-drive', value: state.drive || 'C', maxlength: 1, autocomplete: 'off', spellcheck: 'false'});
  const driveField = E('label', {for: 'file-drive'}, 'Буква диска', drive);
  const accessText = E('p', {class: 'file-help'});
  const accessBadge = E('span', {class: 'file-access-badge'});
  const status = E('p', {class: 'file-status', role: 'status'});
  const crumbs = E('nav', {class: 'file-crumbs', 'aria-label': 'Текущая папка'});
  const listing = E('div', {class: 'file-list'});
  const pager = E('div', {class: 'file-pager'});
  const search = E('input', {type: 'search', placeholder: 'Найти по имени', 'aria-label': 'Поиск на текущей странице'});
  const picker = E('input', {type: 'file', multiple: true, hidden: true, 'aria-label': 'Выбрать файлы для загрузки'});
  const requestAccess = E('button', {class: 'primary', type: 'button', on: {click: () => load('', 0, true)}}, 'Запросить доступ');
  const refresh = E('button', {type: 'button', on: {click: () => load(path, offset)}}, 'Обновить список');
  const upload = E('button', {class: 'primary', type: 'button', on: {click: () => picker.click()}}, 'Загрузить файлы');
  const uploadHint = E('small', {class: 'file-upload-hint'});
  const actions = E('div', {class: 'file-actions'}, search, refresh, upload, picker);
  const browser = E('section', {class: 'file-browser'}, E('div', {class: 'file-browser-head'},
    E('h2', {}, 'Папки и файлы'), accessBadge), crumbs, actions, status, listing, pager, uploadHint);
  const disk = () => scope.value === 'disk';
  const displayRoot = () => disk() ? drive.value + ':' : folders.find(([id]) => id === scope.value)?.[1];
  let path = '', offset = 0, busy = false, current = null;

  function endpoint(op) {
    return '/agents/' + encodeURIComponent(station.value) + '/share/' + op;
  }
  function payload(target) {
    return disk() ? {drive: drive.value, path: target} : {folder: scope.value, path: target};
  }
  function setStatus(message = '', error = false) {
    status.textContent = message;
    status.classList.toggle('error', error);
  }
  function controls() {
    station.disabled = busy;
    scope.disabled = busy || !station.value;
    drive.disabled = busy;
    driveField.hidden = !disk();
    requestAccess.disabled = busy || !station.value || disk() && !/^[A-Z]$/.test(drive.value);
    actions.hidden = !current;
    search.disabled = refresh.disabled = busy;
    upload.disabled = busy;
    upload.hidden = uploadHint.hidden = !current?.upload;
    picker.accept = disk() ? '' : '.txt,.csv,.pdf,.png,.jpg,.jpeg';
    uploadHint.textContent = disk()
      ? 'Перетащите файлы сюда или нажмите «Загрузить файлы». До 2 МиБ на файл.'
      : 'Перетащите сюда TXT, CSV, PDF, PNG или JPEG до 2 МиБ.';
    accessBadge.textContent = current ? (disk() ? 'Доступ к диску открыт' : current.upload ? 'Просмотр и загрузка' : 'Только просмотр') : 'Доступ закрыт';
    accessBadge.classList.toggle('granted', !!current);
    requestAccess.textContent = current && disk() ? 'Запросить доступ заново' : 'Запросить доступ';
    requestAccess.classList.toggle('primary', !current);
    listing.setAttribute('aria-busy', String(busy));
    for (const control of browser.querySelectorAll('button[data-file-action]')) {
      control.disabled = busy || control.hasAttribute('data-file-unavailable');
    }
  }
  function action(label, fn, className = '', unavailable) {
    return E('button', {type: 'button', class: className, 'data-file-action': true,
      'data-file-unavailable': unavailable, title: unavailable, on: {click: fn}}, label);
  }
  function placeholder(title, detail) {
    return E('div', {class: 'file-placeholder'}, E('span', {class: 'file-disk-icon', 'aria-hidden': 'true'}),
      E('h3', {}, title), E('p', {}, detail));
  }
  function draw() {
    crumbs.hidden = !current;
    pager.hidden = !current;
    if (!current) {
      listing.replaceChildren(station.value
        ? placeholder('Запросите доступ', 'После подтверждения на рабочей станции здесь появятся папки и файлы.')
        : placeholder('Выберите рабочую станцию', agents.some(online) ? 'Затем выберите, к чему нужен доступ.' : 'Сейчас нет станций с доступным агентом.'));
      controls();
      return;
    }
    const parts = path ? path.split('/') : [];
    const levels = [displayRoot(), ...parts];
    crumbs.replaceChildren(...levels.flatMap((name, i) => [
      i ? E('span', {'aria-hidden': 'true'}, '›') : null,
      i === parts.length ? E('strong', {'aria-current': 'location'}, name)
        : action(name, () => load(parts.slice(0, i).join('/')), 'link')
    ]).filter(Boolean));
    const items = maintenanceData.filterEntries(current.entries, search.value, 'name');
    const rows = items.map(entry => {
      const fileName = E('span', {class: 'file-name'}, E('span', {class: entry.directory ? 'file-folder-icon' : 'file-document-icon', 'aria-hidden': 'true'}), entry.name);
      return [
        entry.directory ? action(fileName, () => load([...parts, entry.name].join('/')), 'link file-link') : fileName,
        entry.directory ? '—' : humanSize(entry.size),
        date(entry.modified),
        current.disk && !entry.directory ? E('div', {class: 'file-row-actions'},
          action('Скачать', () => transfer('download', entry), '', entry.size > 2 * 1024 * 1024 ? 'Файл превышает лимит 2 МиБ' : undefined),
          action('Удалить', () => confirmDelete(entry), 'danger')) : ''
      ];
    });
    listing.replaceChildren(rows.length ? table(['Имя', 'Размер', 'Изменён', 'Действия'], rows)
      : placeholder(search.value ? 'Совпадений нет' : 'На этой странице нет файлов', search.value ? 'Измените запрос поиска.' : 'Здесь появятся доступные файлы и папки.'));
    const pagination = offset || current.more ? E('div', {class: 'file-row-actions'},
        offset ? action('Назад', () => load(path, offset - 200)) : null,
        E('span', {}, 'Страница ' + (offset / 200 + 1)),
        current.more ? action('Далее', () => load(path, offset + 200)) : null) : null;
    pager.replaceChildren(E('small', {}, 'Объектов на странице: ' + items.length));
    if (pagination) pager.append(pagination);
    if (current.truncated && !current.disk) pager.append(E('small', {}, 'Показано до 200 объектов.'));
    controls();
  }
  function errorMessage(error) {
    if (error.code === 'scope_expired') {
      current = null;
      draw();
    }
    setStatus(error.message, true);
  }
  async function load(target, next = 0, authorize = false, success = '') {
    if (!active() || busy || !station.value) return;
    const diskScope = disk();
    busy = true;
    controls();
    setStatus(authorize ? 'Запрос отправлен. Подтвердите доступ на рабочей станции.' : 'Открываем список файлов…');
    try {
      const input = payload(target);
      if (diskScope) {
        input.offset = next;
        input.authorize = authorize;
      }
      const result = await api(endpoint('list'), 'POST', input);
      if (!active()) return;
      if (diskScope && result.disk_access !== true) throw Error('Для доступа к диску обновите агент на станции.');
      const entries = maintenanceData.liveEntries(result.entries || [], diskScope);
      if (path !== target || offset !== next) search.value = '';
      path = target;
      offset = next;
      current = {entries, upload: result.upload_allowed === true, disk: diskScope,
        more: diskScope && result.truncated, truncated: result.truncated};
      setStatus(success);
    } catch (error) {
      if (active()) errorMessage(error);
    } finally {
      busy = false;
      if (active()) draw();
    }
  }
  function reset() {
    current = null;
    path = '';
    offset = 0;
    search.value = '';
    state.agent = station.value;
    state.scope = scope.value;
    state.drive = drive.value;
    accessText.textContent = disk()
      ? 'Просмотр диска открывается на 5 минут. Скачивание, загрузка и удаление требуют отдельного подтверждения на станции.'
      : scope.value === 'StationShare'
        ? 'Откройте папку обмена, чтобы просмотреть список файлов и загрузить новые.'
        : 'Откройте папку, чтобы просмотреть имена и свойства файлов.';
    setStatus();
    draw();
  }
  function updateScopes() {
    const choices = selected()?.os_info?.os === 'windows' ? [...folders, ['disk', 'Весь диск']] : folders.slice(0, 1);
    scope.replaceChildren(...choices.map(([value, name]) => E('option', {value}, name)));
    scope.value = choices.some(([value]) => value === state.scope) ? state.scope : 'StationShare';
    reset();
  }
  async function transfer(op, entry) {
    if (!active() || busy || !current?.disk) return;
    busy = true;
    controls();
    setStatus('Подтвердите действие с файлом «' + entry.name + '» на рабочей станции.');
    let message = '';
    try {
      const input = {...payload(path), name: entry.name};
      if (op === 'download') {
        const response = await apiResponse(endpoint(op), 'POST', input);
        const blob = await response.blob();
        if (!active()) return;
        const url = URL.createObjectURL(blob);
        const anchor = E('a', {href: url, download: entry.name});
        document.body.append(anchor);
        anchor.click();
        anchor.remove();
        setTimeout(() => URL.revokeObjectURL(url), 1000);
        setStatus('Скачивание началось.');
      } else {
        const result = await api(endpoint(op), 'POST', input);
        if (!result.deleted) throw Error('Станция не подтвердила удаление.');
        message = 'Файл удалён.';
      }
    } catch (error) {
      if (active()) errorMessage(error);
    } finally {
      busy = false;
      if (active()) controls();
    }
    if (message && active()) await load(path, offset, false, message);
  }
  function confirmDelete(entry) {
    modal('Удалить файл?', E('div', {class: 'stack'},
      E('p', {}, 'Файл «' + entry.name + '» будет удалён с диска без перемещения в корзину.'),
      E('div', {class: 'actions'}, button('Отмена', close), button('Запросить удаление', () => {
        close();
        return transfer('delete', entry);
      }, 'danger'))));
  }
  async function copyFiles(files) {
    if (!active() || busy || !current?.upload || !files.length) return;
    if (files.length > 5) {
      setStatus('Выберите до пяти файлов за раз.', true);
      return;
    }
    const diskScope = disk();
    const invalid = files.find(file => !maintenanceData.validUpload(file.name, file.size, diskScope));
    if (invalid) {
      setStatus('Проверьте имя, формат и размер файла «' + invalid.name + '».', true);
      return;
    }
    let done = 0;
    let error = null;
    busy = true;
    controls();
    try {
      for (const file of files) {
        const bytes = new Uint8Array(await file.arrayBuffer());
        if (!active()) return;
        if (bytes.length !== file.size) throw Error('Файл изменился после выбора.');
        const chunks = [];
        for (let i = 0; i < bytes.length; i += 8192) chunks.push(String.fromCharCode(...bytes.subarray(i, i + 8192)));
        setStatus('Подтвердите загрузку файла «' + file.name + '» на рабочей станции.');
        const result = await api(endpoint('upload'), 'POST', {...payload(path), name: file.name, content: btoa(chunks.join(''))});
        if (!result.stored) throw Error('Станция не подтвердила запись.');
        done++;
      }
    } catch (failure) {
      error = failure;
    } finally {
      busy = false;
      if (active()) controls();
    }
    if (!active()) return;
    if (done && error?.code !== 'scope_expired') await load(path, offset, false, 'Файлов загружено: ' + done);
    if (error && active()) {
      if (done) error.message = 'Файлов загружено: ' + done + '. ' + error.message;
      errorMessage(error);
    }
  }

  station.addEventListener('change', updateScopes);
  scope.addEventListener('change', reset);
  drive.addEventListener('input', () => {
    drive.value = drive.value.toUpperCase();
    reset();
  });
  search.addEventListener('input', draw);
  picker.addEventListener('change', async () => {
    const files = [...picker.files];
    picker.value = '';
    await copyFiles(files);
  });
  browser.addEventListener('dragover', event => {
    event.preventDefault();
    const allowed = !!current?.upload && !busy;
    event.dataTransfer.dropEffect = allowed ? 'copy' : 'none';
    browser.classList.toggle('drag-over', allowed);
  });
  browser.addEventListener('dragleave', event => {
    if (!browser.contains(event.relatedTarget)) browser.classList.remove('drag-over');
  });
  browser.addEventListener('drop', event => {
    event.preventDefault();
    browser.classList.remove('drag-over');
    void copyFiles([...event.dataTransfer.files]);
  });
  updateScopes();
  return E('div', {class: 'file-manager'}, E('section', {class: 'file-settings'},
    E('h2', {}, 'Доступ к файлам'), E('label', {for: 'file-station'}, 'Рабочая станция', station),
    E('label', {for: 'file-scope'}, 'Что открыть', scope), driveField, accessText, requestAccess), browser);
};
views.applications = async () => {
  if (!admin()) return empty('Требуются права администратора');
  const currentRender = seq;
  const agents = await api('/agents/');
  const active = () => admin() && page === 'applications' && seq === currentRender;
  if (!active()) return empty('');
  agents.sort((a, b) => a.hostname.localeCompare(b.hostname, 'ru'));
  const station = E('select', {'aria-label': 'Рабочая станция'},
    E('option', {value: ''}, 'Выберите станцию'),
    agents.map(a => E('option', {value: a.id}, a.hostname + (a.status === 'online' ? '' : ' · не в сети'))));
  const managed = E('div');
  const inventory = E('div');
  const status = E('p', {class: 'file-status', role: 'status'});
  const search = E('input', {type: 'search', placeholder: 'Найти установленную программу', 'aria-label': 'Поиск по установленным программам'});
  const installed = E('ul', {class: 'installed-apps'});
  const refresh = button('Обновить списки', load);
  let apps = [], items = [], changing = false, generation = 0;

  const selected = () => agents.find(a => a.id === station.value);
  const endpoint = (id, suffix) => '/agents/' + encodeURIComponent(id) + suffix;
  function setStatus(message = '', error = false) {
    status.textContent = message;
    status.classList.toggle('error', error);
  }
  function showApps() {
    managed.replaceChildren(apps.length ? E('ul', {class: 'managed-apps'},
      apps.map(app => E('li', {},
        E('strong', {}, app.name),
        E('span', {class: 'file-access-badge' + (app.running ? ' granted' : '')},
          app.running ? 'Запущена через Station' : 'Можно запустить'),
        E('button', {type: 'button', class: app.running ? 'danger' : 'primary', disabled: changing,
          'aria-label': (app.running ? 'Закрыть ' : 'Запустить ') + app.name,
          on: {click: () => changeApp(app)}}, app.running ? 'Закрыть' : 'Запустить')
      ))) : empty('На станции не найдено программ, доступных для запуска.'));
  }
  function showInventory() {
    const term = search.value.trim().toLocaleLowerCase('ru');
    const matches = items.filter(name => name.toLocaleLowerCase('ru').includes(term));
    installed.replaceChildren(...matches.map(name => E('li', {}, name)));
    if (!matches.length) installed.append(E('li', {class: 'muted'}, term ? 'Совпадений нет.' : 'Список пока пуст.'));
  }
  async function load() {
    const token = ++generation;
    const agent = selected();
    const current = () => active() && token === generation;
    apps = [];
    items = [];
    search.value = '';
    setStatus();
    if (!agent) {
      managed.replaceChildren(empty('Выберите станцию, чтобы увидеть доступные действия.'));
      inventory.replaceChildren(empty('Выберите станцию, чтобы открыть список программ.'));
      return;
    }
    inventory.replaceChildren(empty('Загружаем список…'));
    const controlAvailable = agent.os_info?.os === 'windows' && agent.status === 'online' && agent.protocol_version >= 2;
    managed.replaceChildren(empty(controlAvailable ? 'Проверяем разрешённые программы…'
      : agent.os_info?.os !== 'windows' ? 'Запуск и закрытие доступны на Windows.'
      : 'Для управления нужна станция в сети с актуальным агентом.'));
    await Promise.all([
      (async () => {
        if (!controlAvailable) return;
        try {
          const result = await api(endpoint(agent.id, '/apps/list'), 'POST', {});
          if (!current()) return;
          apps = result.apps;
          showApps();
        } catch (error) {
          if (current()) managed.replaceChildren(empty(error.code === 'disabled'
            ? 'Обновите Windows-агент для автоматического поиска программ. Если на станции задан ручной список, проверьте его настройки.'
            : error.message));
        }
      })(),
      (async () => {
        try {
          const inv = await api(endpoint(agent.id, '/inventory'));
          if (!current()) return;
          items = Array.isArray(inv?.result?.items) ? inv.result.items.map(String) : [];
          showInventory();
          inventory.replaceChildren(toolbar(
            E('small', {}, inv?.at ? 'Список от ' + date(inv.at) : 'Инвентаризация ещё не проводилась'),
            button('Запросить инвентаризацию', () => jobForm([agent.id], [], 'inventory_summary'))
          ), search, installed);
        } catch (error) {
          if (current()) inventory.replaceChildren(empty(error.message));
        }
      })()
    ]);
  }
  async function changeApp(app) {
    if (changing || !active()) return;
    const id = station.value;
    const action = app.running ? 'close' : 'start';
    changing = station.disabled = refresh.disabled = true;
    showApps();
    setStatus('Запрос отправлен. Подтвердите действие с «' + app.name + '» на рабочей станции.');
    try {
      const result = await api(endpoint(id, '/apps/' + action), 'POST', {id: app.id});
      if (!active()) return;
      apps = result.apps;
      const updated = apps.find(item => item.id === app.id);
      setStatus(action === 'close' ? 'Программа закрыта.' : updated?.running
        ? 'Программа запущена.' : 'Станция выполнила запуск. Отслеживаемый процесс уже завершился.');
    } catch (error) {
      if (!active()) return;
      if (error.code === 'app_running' || error.code === 'app_stopped') {
        try {
          const result = await api(endpoint(id, '/apps/list'), 'POST', {});
          if (active()) apps = result.apps;
        } catch {}
      }
      if (active()) setStatus(error.message, true);
    } finally {
      changing = station.disabled = refresh.disabled = false;
      if (active()) showApps();
    }
  }

  search.addEventListener('input', showInventory);
  station.addEventListener('change', load);
  load();
  return E('div', {class: 'file-manager'}, E('section', {class: 'file-settings'},
    E('h2', {}, 'Станция'), E('label', {}, 'Рабочая станция', station), refresh),
    E('div', {}, panel('Запуск и закрытие',
      E('p', {class: 'app-help muted'}, 'Пользователь подтверждает каждое действие на станции. Закрыть можно программу, запущенную через Station.'),
      status, managed), panel('Установленные программы', inventory)));
};
start();
