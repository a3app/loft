// Runs in the wizard's private WKWebView, on the selected router's origin.
// Login stays in the vendor UI. Do not read credentials or transfer cookies.
function webInstall(phase, arch, version) {
    const event = (state, message, arch) => ({state, message, arch: arch || ''});
    const waiting = event('wait', '');
    const path = location.pathname.replace(/\/$/, '');
    if (path === '/login' || document.querySelector('input[type=password]')) {
        return phase === 'login' ? waiting : event('error', 'Сеанс завершился. Войдите в роутер ещё раз.');
    }
    if (phase === 'login') {
        if (path === '/dashboard') return event('opkg','Проверяем настройки OPKG…');
        if (path !== '/opkg') return waiting;
        if (!document.querySelector('select[name=DISK]')) {
            if (document.querySelector('h1') && !/OPKG/i.test(document.body.innerText) && !/вход|sign in|login/i.test(document.body.innerText))
                return event('error','Откройте доступ к OPKG в настройках роутера.');
            return waiting;
        }
        phase = 'inspect';
    }
    if (window.loftWizard && window.loftWizard.phase === phase) {
        const current = window.loftWizard;
        // WebKit requires a fresh native evaluation to present its file picker
        // after asynchronous directory creation.
        if (current.pick) {
            const pick = current.pick;
            current.pick = null;
            pick();
        }
        return current.result;
    }
    const job = window.loftWizard = {phase, result: waiting};
    const report = (message) => { job.result = event('busy',message); };
    const sleep = ms => new Promise(resolve => setTimeout(resolve,ms));
    const stop = message => { throw new Error(message); };
    async function until(fn, seconds, message, interval=400) {
        const deadline = Date.now()+seconds*1000;
        do {
            const found = await fn();
            if (found) return found;
            await sleep(interval);
        } while (Date.now()<deadline);
        stop(message);
    }
    async function request(url, cmd) {
        const options = {credentials:'same-origin',cache:'no-store',redirect:'error'};
        if (cmd) Object.assign(options,{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({parse:cmd})});
        const resp = await fetch(url,options);
        if (!resp.ok) throw new Error('HTTP '+resp.status);
        return resp.json();
    }
    async function command(cmd) {
        const data = await request('/rci/',cmd);
        const statuses = (Array.isArray(data)?data:[data]).reduce((a,v)=>a.concat(v.status || []),[]);
        if (!statuses.length || statuses.some(v=>!v || v.status!=='message' || /unchanged/i.test(v.message)))
            stop('Роутер не подтвердил операцию OPKG. Проверьте системный журнал.');
    }
    async function installed() {
        try {
            const status = await request('/apps/loft/api/status');
            return /^loft [0-9]/i.test(status.version) && status.arch ? status : null;
        } catch (_) { return null; }
    }
    function platform(info) {
        const hw = [info.device,info.model,info.hw_id,info.hw_version,info.description,info.system,info.ndm && info.ndm.hw_id].join(' ');
        if (/\bNC-1913\b/i.test(hw)) return 'mipsel';
        const cpu = [info.arch,info.architecture,info.machine,info.platform].join(' ');
        if (/\b(aarch64|arm64)\b/i.test(cpu)) return 'aarch64';
        if (/\b(mipsel|mipsle)\b/i.test(cpu)) return 'mipsel';
        if (/\barmv7l?\b/i.test(cpu)) return 'armv7';
        stop('Не удалось определить процессор. Для этого роутера используйте установку через SSH.');
    }
    async function inspect() {
        report('Проверяем модель, версию ОС и встроенную память…');
        const selector = await until(()=>document.querySelector('select[name=DISK] option[value=storage]'),25,
            'Не найдено встроенное хранилище. Проверьте поддержку OPKG и права администратора.');
        const disk = selector.parentElement.value;
        const init = Array.from(document.querySelectorAll('input')).find(el=>/initrc/i.test(el.parentElement.innerText+' '+el.getAttribute('aria-label')+' '+el.name) || el.value==='/opt/etc/init.d/rc.unslung');
        if (!init) stop('Не удалось проверить сценарий запуска OPKG.');
        if (phase === 'checkDisk') {
            if (disk==='storage' && init.value==='/opt/etc/init.d/rc.unslung') {
                await sleep(5000);
                return event('files','Entware готов. Открываем файловый менеджер…',arch);
            }
            await sleep(8000);
            return event('recheck','Ожидаем завершения установки Entware…');
        }
        const current = await installed();
        if (current) return event('done','На этом роутере уже работает '+current.version+'. Настройки сохранены.');
        const info = await request('/rci/show/version');
        if (!/^([5-9]|[1-9][0-9]+)\./.test(info.release || info.title || '')) stop('Для установки нужна NDMS версии 5.0 или новее.');
        const cpu = platform(info);
        if (disk==='storage' && init.value==='/opt/etc/init.d/rc.unslung')
            return event('files','Entware уже установлен. Открываем файловый менеджер…',cpu);
        if (disk!=='-1' || (init.value.trim() && init.value!=='/opt/etc/initrc')) stop('В OPKG уже настроен другой диск или сценарий запуска. Мастер оставил настройки без изменений.');
        if (cpu==='armv7') stop('Для ARMv7 требуется установленный Entware.');
        return event('bootstrap','Устанавливаем Entware во встроенную память…',cpu);
    }
    async function bootstrap() {
        const urls = {mipsel:'https://bin.entware.net/mipselsf-k3.4/installer/mipsel-installer.tar.gz',
            aarch64:'https://bin.entware.net/aarch64-k3.10/installer/aarch64-installer.tar.gz'};
        if (!urls[arch]) stop('Неизвестная платформа.');
        await command('opkg disk storage:/ '+urls[arch]);
        await sleep(15000);
        return event('recheck','Ждём установки базовых пакетов Entware…');
    }
    // NDMS 5 file manager. Match exact tree labels and only the active folder.
    const all = selector=>Array.from(document.querySelectorAll(selector));
    function folder(name) {
        const nodes = all('.ndw-fs-tree-node').filter(n=>n.innerText.trim().split(/\n/)[0].trim()===name ||
            Array.from(n.children).some(c=>c.textContent.trim()===name));
        if (nodes.length>1) stop('Найдено несколько одноимённых папок. Установка остановлена.');
        return nodes[0];
    }
    const selected = n => n.parentElement.classList.contains('ndw-fs-tree-node--active');
    function toolbar(re) {
        return all('button').find(b=>!b.disabled && [b,b.parentElement].some(el=>re.test([el.title,el.getAttribute('aria-label'),el.getAttribute('data-tooltip'),el.innerText].join(' '))));
    }
    async function choose(n) {
        if (!selected(n)) n.click();
        await until(()=>selected(n),8,'Не удалось выбрать папку в хранилище.');
    }
    async function upload() {
        report('Проверяем каталог установки…');
        const root = await until(()=>folder('storage:'),35,'Встроенный файловый менеджер недоступен.');
        await until(()=>folder('etc') && folder('bin'),20,'Не найдены папки Entware во встроенной памяти.');
        if (!folder('install')) {
            await choose(root);
            const create = toolbar(/[CcСс]оздать папку|create (a )?(new )?folder/i);
            if (!create) stop('Не найдена кнопка создания папки в веб-интерфейсе.');
            create.click();
            const field = await until(()=>document.activeElement && document.activeElement.tagName==='INPUT' &&
                document.activeElement.type==='text' && document.activeElement,8,'Не удалось создать папку install.');
            field.value='install';
            field.dispatchEvent(new Event('input',{bubbles:true}));
            const save = await until(()=>all('button').find(b=>!b.disabled && /^(Сохранить|Save)$/i.test(b.innerText.trim())),5,'Недоступно сохранение папки.');
            save.click();
        }
        let dir = await until(()=>folder('install'),20,'Каталог install недоступен.');
        await choose(dir);
        const expand = dir.querySelector('.ndw-fs-tree-node__expansion');
        if (expand && expand.querySelector('[style*="270deg"]')) {
            expand.click();
            await sleep(2000);
            dir = await until(()=>folder('install'),10,'Папка install недоступна.');
            if (dir.parentElement.classList.contains('ndw-fs-tree-node--error'))
                stop('Не удалось проверить содержимое папки install.');
        }
        if (all('.ndw-fs-tree-node').some(n=>/\.(ipk|tgz|tar\.gz)\b/i.test(n.innerText)))
            stop('В хранилище найден другой установочный архив. Проверьте папку install перед повторной попыткой.');
        if (!selected(dir)) await choose(dir);
        const file='loft-ndms-'+version+'-'+arch+'.tar.gz';
        report('Загружаем '+file+'. Через облако это может занять несколько минут.');
        const uploadButton=toolbar(/загрузить файл|upload file/i);
        const input = document.querySelector('input[type=file]');
        if (!uploadButton && !input) stop('Не найдено поле загрузки файлов.');
        await new Promise(resolve=>{
            job.pick=()=>{ (uploadButton || input).click(); resolve(); };
        });
        await until(()=>{
            const text=document.body.innerText;
            if (/ошибка загрузки|upload failed/i.test(text)) stop('Роутер отклонил загрузку.');
            return folder(file) || (text.includes(file) && /успешно загружен|successfully uploaded|uploaded successfully/i.test(text));
        },420,'Передача файла не подтверждена. Проверьте папку install.');
        report('Подключаем хранилище заново и запускаем Loft…');
        try { await command('no opkg disk'); }
        catch (_) {
            // A lost response can mean the disk was detached successfully.
            try { await command('opkg disk storage:/'); }
            catch (_) { stop('Нет подтверждения подключения OPKG. Проверьте встроенное хранилище в панели роутера.'); }
            stop('Связь прервалась. Хранилище подключено повторно. Проверьте журнал OPKG.');
        }
        try { await command('opkg disk storage:/'); }
        catch (_) {
            await sleep(2500);
            try { await command('opkg disk storage:/'); }
            catch (_) { stop('Проверьте OPKG. Если диск отключён, выберите «Встроенное хранилище» и сохраните настройки.'); }
        }
        report('Проверяем запуск панели Loft…');
        const status=await until(installed,120,'Нет подтверждения запуска Loft. Проверьте журнал OPKG.',3000);
        if (status.arch!==arch || status.version.split(' ')[1]!==version) stop('Панель ответила, но версия или платформа Loft не совпадает.');
        return event('done','Loft '+version+' запущен. Можно добавить подключение.');
    }
    const work = phase==='bootstrap' ? bootstrap : phase==='upload' ? upload : inspect;
    work().then(result=>{job.result=result;}).catch(err=>{
        job.result=event('error',/[а-яё]/i.test(err.message) ? err.message : 'Панель не подтвердила действие. Проверьте связь, права администратора и журнал OPKG.');
    });
    return job.result;
}
