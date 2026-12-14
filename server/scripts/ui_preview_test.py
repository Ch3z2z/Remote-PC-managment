"""Browser test with mocked API. Requires playwright and Chromium; no network needed."""
import os,json
from pathlib import Path
from urllib.parse import urlsplit
from playwright.sync_api import sync_playwright
root=Path(__file__).resolve().parents[1]/'internal/webui/static'
aid='00000000-0000-4000-8000-000000000001'; gid='00000000-0000-4000-8000-000000000002'; jid='00000000-0000-4000-8000-000000000003'; now='2026-12-13T14:30:00Z'
agents=[{'id':aid,'hostname':'BER-LAB-01','status':'online','protocol_version':2,'last_seen':now,'os_info':{'os':'windows','arch':'amd64'}},* [{'id':f'00000000-0000-4000-8000-{i+10:012}', 'hostname':name,'status':state,'protocol_version':2,'last_seen':now,'os_info':{'os':'linux'}} for i,(name,state) in enumerate([('BER-LAB-02','online'),('FRA-DEV-01','online'),('FRA-DEV-02','offline'),('FRA-OFFICE-03','online'),('MUC-LAB-01','offline')])]]
groups=[{'id':gid,'name':'Berlin Lab'}]; jobs=[{'id':jid,'kind':'health_check','created_at':now,'run_at':now}]; sample={'cpu_usage':32.6,'mem_usage':61.2,'disk_total_gb':512,'disk_free_gb':209.8,'received_at':now}
data={'/auth/me':{'username':'admin','role':'admin','id':'admin'},'/overview':{'agents':6,'groups':1,'queued':3,'running':2,'succeeded':18,'failed':1,'alerts':2},'/agents/':agents,'/groups':groups,'/jobs':jobs,'/templates':[], '/alerts':[], '/users':[], '/audit':[],f'/agents/{aid}':agents[0],f'/agents/{aid}/telemetry/latest':sample,f'/agents/{aid}/telemetry/history':[dict(sample,cpu_usage=25+i*3,mem_usage=50+i) for i in range(10)],f'/agents/{aid}/inventory':None,f'/groups/{gid}/members':[aid],f'/jobs/{jid}':dict(jobs[0],targets=[{'agent_id':aid,'state':'succeeded','attempt':1,'result':{'ok':True}}]),f'/jobs/{jid}/history':[]}

assets = {
    "/app.js": ("app.js", "application/javascript"),
    "/style.css": ("style.css", "text/css"),
    "/maintenance-data.js": ("maintenance-data.js", "application/javascript"),
}
def serve(route):
    path = urlsplit(route.request.url).path
    name, mime = assets.get(path, ("index.html", "text/html"))
    route.fulfill(content_type=f"{mime}; charset=utf-8", body=(root / name).read_text(encoding="utf-8"))

mock_api = """data => {
    window.mock = data;
    window.shareRequests = [];
    const managedApps = [{id: 'editor', name: 'editor.exe', running: false}];
    const diskFiles = [
        {name: 'Фото', directory: true, size: 0, modified: '2026-12-13T14:30:00Z'},
        {name: 'report.txt', directory: false, size: 7, modified: '2026-12-13T14:30:00Z'},
    ];
    window.fetch = async (path, opt = {}) => {
        const key = path.split('?')[0].replace('/api/v1', '');
        if (opt.method === 'POST') {
            const body = JSON.parse(opt.body || '{}');
            if (key.includes('/apps/')) {
                const action = key.split('/').at(-1);
                if (action !== 'list' && body.id !== 'editor') throw Error('unexpected app ID');
                if (action === 'start') managedApps[0].running = true;
                if (action === 'close') managedApps[0].running = false;
                return new Response(JSON.stringify({apps: managedApps}));
            }
            if (key.includes('/share/')) {
                const op = key.split('/').at(-1);
                shareRequests.push({op, ...body});
                if (body.drive !== 'C') throw Error('unexpected disk');
                if (op === 'list') return new Response(JSON.stringify({
                    root_name: 'C:', entries: body.path ? [] : diskFiles,
                    disk_access: true, upload_allowed: true,
                }));
                if (op === 'download') return new Response('example');
                if (op === 'delete') {
                    diskFiles.splice(diskFiles.findIndex(file => file.name === body.name), 1);
                    return new Response(JSON.stringify({deleted: true}));
                }
                if (op === 'upload') {
                    diskFiles.push({name: body.name, directory: false, size: atob(body.content).length, modified: '2026-12-13T14:30:00Z'});
                    return new Response(JSON.stringify({stored: true}));
                }
            }
            if (key === '/groups') mock[key].push({id: 'new-group', name: body.name});
            if (key === '/jobs') {
                if (!body.agent_ids.length || !opt.headers['Idempotency-Key']) throw Error('missing targets/key');
                mock[key].push({id: 'new-job', kind: body.kind, created_at: '2026-12-13T14:30:00Z', run_at: '2026-12-13T14:30:00Z'});
            }
            return new Response(JSON.stringify({ok: true, id: 'new-job'}));
        }
        return new Response(JSON.stringify(mock[key] ?? null), {status: key in mock ? 200 : 404});
    };
    window.EventSource = class {
        constructor() { setTimeout(() => this.onopen?.(), 0); }
        close() {}
        addEventListener() {}
    };
}"""

with sync_playwright() as pw:
    browser = pw.chromium.launch(executable_path=os.environ.get("CHROMIUM", "/usr/bin/chromium"), args=["--no-sandbox"])
    page = browser.new_page(viewport={"width": 1440, "height": 1000}, device_scale_factor=1)
    page.set_default_timeout(5000)
    errors = []
    page.on("pageerror", lambda error: errors.append(str(error)))
    page.route("http://station.test/**", serve)
    page.add_init_script(f"({mock_api})({json.dumps(data)});")
    page.goto("http://station.test/")
    page.get_by_role("heading", name="Обзор", exact=True).wait_for()
    page.get_by_text("Успешные операции").wait_for()

    if os.environ.get("STATION_SCREENSHOT"):
        page.screenshot(path=os.environ["STATION_SCREENSHOT"], full_page=True)

    page.get_by_role("link", name="Рабочие станции").click()
    page.wait_for_url("**/agents")
    page.get_by_text("BER-LAB-01").wait_for()
    page.get_by_placeholder("Поиск по имени или ID").fill("BER-LAB-01")
    assert page.get_by_text("FRA-DEV-01", exact=True).count() == 0
    page.get_by_role("button", name="BER-LAB-01").click()
    page.get_by_text("История CPU / RAM · 24 часа").wait_for()
    page.get_by_role("button", name="Закрыть").click()

    page.get_by_role("link", name="Группы", exact=True).click()
    page.get_by_role("button", name="Создать группу").click()
    page.get_by_label("Название").fill("Test Group")
    page.get_by_role("button", name="Сохранить").click()
    page.get_by_role("button", name="Test Group").wait_for()

    page.get_by_role("link", name="Задания", exact=True).click()
    page.get_by_role("button", name="Создать задание").click()
    page.get_by_label("BER-LAB-01").check()
    page.locator("dialog").get_by_role("button", name="Создать задание").click()
    page.get_by_role("heading", name="Последние 100 заданий").wait_for()
    assert page.evaluate('mock["/jobs"].length') == 2

    page.reload()
    page.wait_for_url("**/jobs")
    page.locator('a[href="/jobs"][aria-current="page"]').wait_for()
    page.go_back()
    page.wait_for_url("**/groups")
    page.locator('a[href="/groups"][aria-current="page"]').wait_for()
    page.go_forward()
    page.wait_for_url("**/jobs")
    page.locator('a[href="/jobs"][aria-current="page"]').wait_for()
    page.goto("http://station.test/alerts")
    page.get_by_role("heading", name="Оповещения", exact=True).first.wait_for()

    page.get_by_role("link", name="Программы", exact=True).click()
    page.get_by_label("Рабочая станция", exact=True).select_option(aid)
    page.get_by_role("button", name="Запустить editor.exe", exact=True).click()
    page.get_by_text("Программа запущена.", exact=True).wait_for()
    page.get_by_role("button", name="Закрыть editor.exe", exact=True).click()
    page.get_by_text("Программа закрыта.", exact=True).wait_for()
    if os.environ.get("STATION_APPS_SCREENSHOT"):
        page.screenshot(path=os.environ["STATION_APPS_SCREENSHOT"], full_page=True)

    page.get_by_role("link", name="Файлы", exact=True).click()
    page.get_by_label("Рабочая станция", exact=True).select_option(aid)
    page.get_by_label("Что открыть").select_option("disk")
    assert page.evaluate("shareRequests.length") == 0
    page.get_by_role("button", name="Запросить доступ", exact=True).click()
    page.get_by_text("Доступ к диску открыт").wait_for()
    assert page.evaluate("shareRequests[0].authorize") is True
    assert page.get_by_role("navigation", name="Текущая папка").inner_text() == "C:"
    if os.environ.get("STATION_FILES_SCREENSHOT"):
        page.screenshot(path=os.environ["STATION_FILES_SCREENSHOT"], full_page=True)
    page.get_by_role("button", name="Фото", exact=True).click()
    page.get_by_text("На этой странице нет файлов").wait_for()
    page.get_by_role("button", name="C:", exact=True).click()
    page.get_by_text("report.txt", exact=True).wait_for()
    with page.expect_download() as download:
        page.get_by_role("button", name="Скачать", exact=True).click()
    assert download.value.suggested_filename == "report.txt"
    page.get_by_role("button", name="Удалить", exact=True).click()
    page.get_by_role("button", name="Запросить удаление", exact=True).click()
    page.get_by_text("Файл удалён.", exact=True).wait_for()
    assert page.get_by_text("report.txt", exact=True).count() == 0
    page.locator("input[type=file]").set_input_files({"name": "example.bin", "mimeType": "application/octet-stream", "buffer": b"data"})
    page.get_by_text("example.bin", exact=True).wait_for()
    page.set_viewport_size({"width": 390, "height": 844})
    assert page.evaluate("document.documentElement.scrollWidth === innerWidth")
    assert not errors, errors
    browser.close()
    print("Mocked browser test passed: app launch and close, file access and mobile layout")
