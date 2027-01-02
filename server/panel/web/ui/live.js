/* loft-panel live layer.
   Markup and drawing come from design/index.html (the mock). Served by
   loft-panel, this file replaces every sample with the server's data or an
   empty state: sign-in, the setup wizard (owner, domain and DNS, certificate, first
   member, packages), the overview, members, Segments and Domains. Opened from disk
   (no /api), the page stays a plain mock. */
//
// How it plugs in. `make panel-ui` copies design/index.html to web/ui/index.html,
// adds a startup notice, the live script and a small "lp-boot" style that
// hides the page until this file has decided what to show (so the mock's sample
// data never flashes). The mock is plain global code: a state object S, a route
// table V (V[route]() returns the HTML of a page), FULL (routes drawn full screen
// without the menu), render(), go(route), dialog(), toast(), and sample arrays such
// as NETS (the node's networks with their members and segments) and PKG. This
// file runs after the mock, so it can:
//   - replace V[route] with functions that draw from server data;
//   - wrap the mock's global action functions (window.saveMember, window.delVlan…):
//     the mock version still edits the in-page model, then this file sends the
//     result to the server;
//   - put new actions on window.LIVE (the object L below), called from onclick
//     attributes in the HTML it draws, e.g. onclick="LIVE.pkgInstall('mail')".
//
// The server is loft-panel (Go, server/panel/web/*.go). Every call goes through
// api(): JSON in and out, the session cookie, and a CSRF token header on writes.
// Errors come back in English; RU below turns them into the page's Russian text
// (and i18n.js turns that into English or Chinese when the user picks them).
// Slow work that may restart services (applying network.conf, packages, updates,
// backups) runs as a server-side job that the page polls.
//
// Words used below:
//   member   - a device or person allowed into the loft network; it has its own
//              key (lt_...) in the node's members.keys file;
//   segment  - a VLAN inside the network: members in one segment see each other;
//   node     - loft-node, the overlay server on :443 that this panel manages;
//   channel  - an upstream connection of the server (WireGuard, OpenVPN, proxy…)
//              that traffic can leave through instead of the server's own address;
//   front    - a way the client carries loft traffic over HTTPS: plain GET
//              requests (the default, "get"), WebSocket, HTTP/2, QUIC, HTTP/3, L3;
//   decoy    - a real website behind the node: everything that is not loft goes
//              there (here: nginx with the panel), so a scanner sees a site;
//   helper   - loft-panel-adm, the root process that writes system files for the
//              panel, which itself runs without privileges.
//
// Note on text: the panel's i18n test collects every Russian string in this file
// (outside comments) and requires an English and a Chinese entry for it in
// design/en.js and design/zh.js. Comments must stay free of Cyrillic.
(() => {
  // L holds everything loaded from the server (L.me: who is signed in, L.sha: the
  // SHA-256 of the network.conf the draft is based on, L.node: node service state,
  // L.wz: wizard progress) and the actions the drawn HTML calls as LIVE.x().
  const L = { csrf: '', me: null, sha: '', node: null, info: null, wz: null };
  window.LIVE = L;
  // The network screens share one access right, "network", on the server.
  const netRight = k => k === 'forward' ? 'forward' : (k === 'prio' || k === 'iface-priorities' || k === 'channels' || k === 'addrs' || k === 'adapters' || k === 'network') ? 'network' : k;

  // api is the one way to the server. It adds the CSRF token to every write,
  // sends the user to sign-in on 401, and throws an Error with the message
  // already translated by ru(); e.status holds the HTTP code (0 when offline),
  // e.raw the server's own English text.
  async function api(method, path, body) {
    const opt = { method, headers: { Accept: 'application/json' }, credentials: 'same-origin' };
    if (body !== undefined) { opt.headers['Content-Type'] = 'application/json'; opt.body = JSON.stringify(body); }
    if (method !== 'GET' && L.csrf) opt.headers['X-CSRF-Token'] = L.csrf;
    // Limit only reads that hold the initial page behind the loading screen.
    // Keep the timeout active through response.json(), including slow bodies.
    const controller = method === 'GET' && window.loftBoot ? new AbortController() : null;
    if (controller) opt.signal = controller.signal;
    const timer = controller && setTimeout(() => controller.abort(), 12000);
    let r, j;
    try {
      r = await fetch(path, opt);
      try { j = await r.json(); } catch (e) {
        if (controller && r.ok) throw e;
        j = {};
      }
    } catch (e) {
      throw Object.assign(new Error('Нет связи с панелью — проверьте подключение и повторите'), { status: 0, offline: true });
    } finally { clearTimeout(timer); }
    if (r.status === 401 && path !== '/api/login') { L.me = null; go('login'); }
    if (!r.ok) throw Object.assign(new Error(ru(j.error || ('HTTP ' + r.status))), { status: r.status, raw: j.error });
    return j;
  }
  const sleep = ms => new Promise(r => setTimeout(r, ms));
  // a second click while a save is in flight is dropped
  const once = fn => { let busy = false; return async (...a) => { if (busy) return; busy = true; try { return await fn(...a); } finally { busy = false; } }; };
  const LOC = () => ({ en: 'en-GB', zh: 'zh-CN', ru: 'ru-RU' }[(window.I18N && I18N.lang) || 'ru'] || 'ru-RU'); // dates follow the language

  /* The server speaks English (it is an API); the page speaks Russian. */
  // Each entry is [pattern, make-text]; the first pattern that matches the
  // server's error wins, so more specific patterns must come first.
  // An error with no match is shown as the server wrote it.
  const RU = [
    [/select a device for this member$/, () => 'Выберите порт и конкретное устройство'],
    [/(invalid forwarding device|unknown device for this member)$/, () => 'Устройство не найдено на этом порту'],
    [/^member offline$/, () => 'Устройство не в сети'],
    [/^multiple active devices for member$/, () => 'Участник подключён с нескольких устройств'],
    [/^L3 session required$/, () => 'Требуется подключение L3'],
    [/^rules changed, reload the page$/, () => 'Правила изменились. Обновите список.'],
    [/conflicting rule for /, () => 'Этот вход уже занят другим правилом'],
    [/is reserved by loft$/, () => 'Порт или имя зарезервированы для loft'],
    [/enter an exact domain and a single port$/, () => 'Укажите домен и один внешний порт'],
    [/select users or roles$/, () => 'Выберите пользователя или роль'],
    [/enter source IPs or subnets$|invalid source /, () => 'Укажите IP или подсеть источника'],
    [/select an authorized member, reserved IP or routed LAN address$/, () => 'Выберите участника, закреплённый IP или адрес из маршрутов сети'],
    [/invalid port or range/, () => 'Проверьте порты'],
    [/^access denied$/, () => 'Доступ запрещён'],
    [/^wrong login or password$/, () => 'Неверный логин или пароль'],
    [/^wrong setup code$/, () => 'Неверный код установки'],
    [/^too many attempts/, () => 'Слишком много попыток — подождите и попробуйте снова'],
    [/^password: at least (\d+) characters$/, m => `Пароль — не короче ${m[1]} знаков`],
    [/^password: no line breaks or colons$/, () => 'В пароле не должно быть переводов строки и двоеточий'],
    [/^login: lowercase Latin letters, digits, _ and -, up to 31$/, () => 'Логин: строчная латиница, цифры, _ и -, до 31 знака'],
    [/^account (\S+) exists$/, m => `Учётная запись ${m[1]} уже есть`],
    [/^no such account$/, () => 'Такой учётной записи нет'],
    [/^(\S+) is a reserved name$/, m => `Имя ${m[1]} занято системой`],
    [/^root: only its SSH keys can change here$/, () => 'У root здесь меняются только SSH-ключи'],
    [/^root cannot be deleted$/, () => 'root удалить нельзя'],
    [/^this leaves no account that can log in by key and become root$/, () => 'Так на сервер будет не войти: не останется учётки, которая входит по ключу и может стать root'],
    [/^not an SSH public key: (.*)$/, m => `Это не открытый SSH-ключ: ${m[1]}`],
    [/^at most 100 keys$/, () => 'Не больше 100 ключей'],
    [/^password: at least 9 characters, no colons or line breaks$/, () => 'Пароль — не короче 9 знаков, без двоеточий и переводов строки'],
    [/^(\S+): unusual home directory/, m => `У ${m[1]} необычный домашний каталог — правьте его вручную`],
    [/^failed logins: 1 to 100$/, () => 'Неудачных входов: от 1 до 100'],
    [/^window: 1 to 1440 minutes$/, () => 'Окно: от 1 до 1440 минут'],
    [/^ban: a minute to a year, or for good$/, () => 'Блокировка: от минуты до года или навсегда'],
    [/^ban: 1 day, 7 days or for good$/, () => 'Блокировка: 24 часа, 7 дней или навсегда'],
    [/^"(.*)" is not an address or a subnet$/, m => `«${m[1]}» — не адрес и не подсеть`],
    [/^at most 200 allowed addresses$/, () => 'В белом списке не больше 200 адресов'],
    [/^the guard package \(fail2ban\) is not installed$/, () => 'Пакет «Защитник» не установлен'],
    [/^fail2ban did not accept the configuration: (.*)$/, m => `fail2ban не принял настройки, прежние возвращены: ${m[1]}`],
    [/^fail2ban did not reload: (.*)$/, m => `fail2ban не перезапустился: ${m[1]}`],
    [/^that would ban your own address (.*)$/, m => `Так заблокируется ваш собственный адрес ${m[1]}`],
    [/^the loopback cannot be banned$/, () => 'Петлю заблокировать нельзя'],
    [/^(\S+) is on the allowed list$/, m => `${m[1]} — в белом списке`],
    [/^set a recovery phrase first$/, () => 'Сначала задайте фразу восстановления'],
    [/^a copy always holds the node and the panel$/, () => 'В копию всегда входят нода и панель'],
    [/^choose what to restore$/, () => 'Выберите, что восстановить'],
    [/^"(.*)" is not a copy$/, m => `«${m[1]}» — не копия`],
    [/^the recovery phrase is too short$/, () => 'Фраза восстановления слишком короткая'],
    [/^the recovery phrase does not match this copy$/, () => 'Фраза не подходит к этой копии'],
    [/^not a loft backup/, () => 'Это не копия loft'],
    [/^the copy has no (\S+) part$/, m => `В копии нет части «${({ node: 'нода', panel: 'панель', mail: 'почта' })[m[1]] || m[1]}»`],
    [/^the copy('s archive| is cut off| is damaged)(.*)$/, m => 'Копия повреждена или обрезана' + (m[2] ? ': ' + m[2].replace(/^[:\s]+/, '') : '')],
    [/^the copy of the current state failed, nothing was restored: (.*)$/, m => `Не удалась копия текущего состояния, ничего не восстановлено: ${m[1]}`],
    [/^cannot determine mail backup contents: (.*)$/, m => `Не удалось проверить почту. Копия не создана. ${m[1]}`],
    [/^files restored, service checks failed \(previous copy (.*?)\): ([\s\S]*)$/, m => `Файлы восстановлены с ошибками служб. Предыдущая копия — ${m[1]}\n${m[2]}`],
    [/^the copy was made but not carried to the store: (.*)$/, m => `Копия сделана, но не перенесена в хранилище: ${ru(m[1])}`],
    [/^the copy failed: (.*)$/, m => `Копия не сделана: ${m[1]}`],
    [/^the job was replaced by another one$/, () => 'Задание вытеснено другим'],
    [/^(S3 needs .*|S3 needs the secret key)$/, () => 'Для S3 нужны адрес, бакет и оба ключа'],
    [/^SFTP needs a server and a user$/, () => 'Для SFTP нужны сервер и пользователь'],
    [/^the directory must be an absolute path$/, () => 'Каталог — полный путь, от /'],
    [/^"(.*)" is not a directory path$/, m => `«${m[1]}» — не путь к каталогу`],
    [/^(\S+) cannot hold copies$/, m => `В ${m[1]} копии держать нельзя`],
    [/^"(.*)" is not an https:\/\/ address$/, m => `«${m[1]}» — не адрес https://`],
    [/^(\S+) did not let the key in/, m => `${m[1]} не пустил по ключу — добавьте ключ сервера в authorized_keys`],
    [/^the server's host key changed/, () => 'Ключ хоста сервера изменился: если его переустановили, добавьте хранилище заново'],
    [/^the copy is over 5 GB/, () => 'Копия больше 5 ГБ — столько S3 за одну загрузку не принимает'],
    [/^keep 1 to 1000 copies$/, () => 'Хранить от 1 до 1000 копий'],
    [/^schedule: daily, weekly or off; keep 1 to 1000 copies$/, () => 'Расписание и число копий заданы неверно'],
    [/^no such store$/, () => 'Такого хранилища нет'],
    [/^(catch-all|forwarding): (.*)$/, m => `${m[1] === 'catch-all' ? 'Ловить всё' : 'Пересылка'}: ${ru(m[2])}`],
    [/^"(.*)" is not an e-mail address$/, m => `«${m[1]}» — не адрес почты`],
    [/^"(.*)" is not a domain name$/, m => `«${m[1]}» — не доменное имя`],
    [/^"(.*)" is not a DKIM selector$/, m => `«${m[1]}» — не селектор DKIM: латиница, цифры и дефис`],
    [/^(\S+) is not a mail domain of this server$/, m => `${m[1]} — не почтовый домен этого сервера`],
    [/^at most (\d+) addresses$/, m => `Не больше ${m[1]} адресов`],
    [/^a box cannot forward to itself$/, () => 'Ящик не может пересылать сам себе'],
    [/^a new mailbox needs a password$/, () => 'Новому ящику нужен пароль'],
    [/^(\S+) is an alias$/, m => `${m[1]} — уже псевдоним`],
    [/^(\S+) is a mailbox$/, m => `${m[1]} — уже ящик`],
    [/^alias (\S+) exists$/, m => `Псевдоним ${m[1]} уже есть`],
    [/^an alias needs somewhere to deliver$/, () => 'Укажите, куда доставлять'],
    [/^an alias cannot deliver to itself$/, () => 'Псевдоним не может доставлять сам себе'],
    [/^no such (mail domain|mailbox|alias)$/, m => ({ 'mail domain': 'Такого почтового домена нет', mailbox: 'Такого ящика нет', alias: 'Такого псевдонима нет' })[m[1]]],
    [/^mailbox is disabled$/, () => 'Ящик выключен'],
    [/^webmail is not installed$/, () => 'Веб-почта не установлена'],
    [/^webmail is not available for this domain$/, () => 'Веб-почта недоступна для этого домена'],
    [/^no panel user (.*)$/, m => `Нет пользователя панели ${m[1]}`],
    [/^at most (\d+) (mail domains|mailboxes|aliases)$/, m => `Не больше ${m[1]} ${({ 'mail domains': 'почтовых доменов', mailboxes: 'ящиков', aliases: 'псевдонимов' })[m[2]]}`],
    [/^quota: 0 to \d+ MB$/, () => 'Объём ящика: от 0 до 1 ТБ'],
    [/^the mail server package is not installed$/, () => 'Пакет «Почтовый сервер» не установлен'],
    [/^the mail configuration did not pass its check: (.*)$/, m => `Настройка не прошла проверку Postfix или Dovecot, прежние файлы возвращены: ${m[1]}`],
    [/^mail did not restart: (.*)$/, m => `Почта не перезапустилась, прежние файлы возвращены: ${m[1]}`],
    [/^webmail site: (.*)$/, m => `Сайт веб-почты не принят nginx: ${m[1]}`],
    [/^DKIM key of (\S+): (.*)$/, m => `Ключ DKIM для ${m[1]}: ${m[2]}`],
    [/^(\S+) is in no zone on the Domains screen$/, m => `${m[1]} нет среди зон в «Доменах»`],
    [/^zone (\S+) is managed by hand$/, m => `Зона ${m[1]} ведётся вручную: записи вносятся у регистратора`],
    [/^(\S+) does not resolve yet/, m => `Имя ${m[1]} пока не находится в DNS: добавьте A-запись на этот сервер и подождите несколько минут`],
    [/^(\S+) points at (.+), this server is (.+)$/, m => `${m[1]} указывает на ${m[2]}, а этот сервер — ${m[3]}. Исправьте A-запись`],
    [/^http:\/\/(\S+)\/ does not reach the panel \((.*)\): port 80/, m => `Запрос http://${m[1]}/ не дошёл до панели (${m[2]}): порт 80 должен быть открыт и вести на этот сервер`],
    [/^Let's Encrypt could not check http:\/\/(\S+)\/: (.*)$/, m => `Let’s Encrypt не смог проверить http://${m[1]}/: ${m[2]}`],
    [/^member keys are not kept$/, () => 'Ключи участников в панели не хранятся'],
    [/^key is not stored$/, () => 'Ключ этого участника в панели не сохранён'],
    [/^no stored key for this member$/, () => 'Ключ этого участника в панели не сохранён'],
    [/^member id required$/, () => 'Укажите идентификатор участника'],
    [/^member (\S+) already exists$/, m => `Участник сети ${m[1]} уже есть — выберите другой идентификатор`],
    [/^member id "(.*)": /, m => `Идентификатор «${m[1]}»: только латиница, цифры, точка, дефис, подчёркивание; до 64 знаков`],
    [/^network\.conf changed since it was opened/, () => 'network.conf изменили, пока вы его правили: обновите страницу и примените снова'],
    [/^loft-node did not start with (.*?)(, the (old|previous) .* is back)?: (.*)$/, m => `Нода не запустилась с новыми настройками${m[2] ? ', прежние возвращены' : ''}: ${m[4]}`],
    [/^loft-panel-adm is not running$/, () => 'Служба loft-panel-adm не запущена'],
    [/^"(.*)" is not a DNS name/, m => `«${m[1]}» — не имя вида vpn.example.net`],
    [/^your role cannot do this$/, () => 'Вашей роли это недоступно'],
    [/^stale page: reload$/, () => 'Страница устарела — обновите её'],
    [/^another job is running/, () => 'Уже идёт другое задание — дождитесь его окончания'],
    [/^a package job is running/, () => 'Идёт задание с пакетами — дождитесь его окончания'],
    [/^the job stopped before it finished$/, () => 'Задание прервалось, не закончив (сервер перезагружался?) — запустите его снова'],
    [/^could not start the job: (.*)$/, m => `Задание не запустилось: ${m[1]}`],
    [/^(install|remove|upgrade) (\S+): (.*)$/, m => `${{ install: 'Установка', remove: 'Удаление', upgrade: 'Обновление' }[m[1]]} «${PT[m[2]] || m[2]}»: ${ru(m[3])}`],
    [/^apt-get (\S+) failed: (.*)$/, m => `apt-get ${m[1]} завершился с ошибкой (${m[2]}) — подробности в журнале`],
    [/^(\S+) did not start \(its log is above\)$/, m => `служба ${m[1]} не запустилась — её журнал ниже`],
    [/^the (\S+) repository has no packages for this OS \((.*)\)$/, m => `В репозитории ${m[1]} нет пакетов для этой ОС (${m[2]})`],
    [/^release (\S+) did not come up \((.*)\): (\S+) is back$/, m => `Версия ${m[1]} не поднялась (${m[2]}) — возвращена ${m[3]}`],
    [/^(\S+): SHA-256 .* does not match the catalog$/, m => `${m[1]}: контрольная сумма не совпала с каталогом — файл не установлен`],
    [/^(\S+): SHA-256 .* does not match/, m => `${m[1]}: контрольная сумма не совпала с SHA256SUMS — файл не установлен`],
    [/^port (\d+) is used by (.*)$/, m => `Порт ${m[1]} занят: ${m[2]}`],
    [/^package "mtproto" is not installed$/, () => 'Прокси Telegram MTProto не установлен'],
    [/^"(.*)" is not a DNS name like cloudflare.com$/, m => `«${m[1]}» — не имя вида cloudflare.com`],
    [/^package "(\S+)" has no build for (\S+)$/, m => `Для «${PT[m[1]] || m[1]}» нет сборки под ${m[2]}`],
    [/^version (\S+) is already installed$/, m => `Версия ${m[1]} уже установлена`],
    [/^GitHub is not reachable: (.*)$/, m => `GitHub недоступен: ${ru(m[1])}`],
    [/^GitHub answered HTTP (\d+)$/, m => `GitHub ответил HTTP ${m[1]}`],
    [/^no release carries the panel yet$/, () => 'В релизах пока нет сборки панели'],
    [/^notify: recipient is not an e-mail address$/, () => '«Кому» — не адрес почты'],
    [/^notify: sender is not an e-mail address$/, () => '«Отправитель» — не адрес почты'],
    [/^notify: SMTP server is not a host name$/, () => 'SMTP-сервер — имя вида smtp.example.net'],
    [/^notify: SMTP port is out of range$/, () => 'Порт — число от 1 до 65535'],
    [/^notify: save the recipient and the SMTP server first$/, () => 'Сначала сохраните получателя и SMTP-сервер'],
    [/^SMTP login: (.*)$/, m => `SMTP-сервер не принял логин или пароль: ${m[1]}`],
    [/^SMTP (STARTTLS|sender|recipient)?:? ?(.*)$/, m => `Ошибка SMTP${m[1] ? ' (' + ({ STARTTLS: 'STARTTLS', sender: 'отправитель', recipient: 'получатель' }[m[1]]) + ')' : ''}: ${m[2]}`],
    [/^unknown time zone/, () => 'Такого часового пояса сервер не знает'],
    [/^invalid transparent logo$/, () => 'Нужен логотип с прозрачным фоном.'],
    [/^bad settings$/, () => 'Недопустимое значение'],
    [/^sign in$/, () => 'Войдите снова'],
    [/^the provider refused the token$/, () => 'Провайдер не принял токен'],
    [/^the provider answered HTTP (\d+): (.*)$/, m => `Провайдер ответил HTTP ${m[1]}: ${m[2]}`],
    [/^the current password is wrong$/, () => 'Текущий пароль неверен'],
    [/^access check failed: (.*)$/, m => `Доступ не проверен: ${ru(m[1])}`],
    [/^Namecheap: the API user and key do not match, or API access is off .*$/, () => 'Namecheap: пользователь API и ключ не подходят друг к другу или API выключен (Profile → Tools → API Access). Пользователь — имя аккаунта, не e-mail'],
    [/^zone (\S+) is not in this Cloudflare account$/, m => `Зоны ${m[1]} нет в этом аккаунте Cloudflare`],
    [/^the provider does not serve (\S+): (.*)$/, m => `Провайдер не обслуживает ${m[1]}: ${ru(m[2])}`],
    [/^zone: a domain like/, () => 'Зона — домен вида example.com'],
    [/^zone (\S+) uses this provider/, m => `Зона ${m[1]} использует этот доступ — сначала перенесите или удалите её`],
    [/^zone saved, but: (.*)$/, m => `Зона сохранена, но: ${m[1]}`],
    [/^record name: /, () => 'Имя записи — @ или имя внутри зоны'],
    [/^A: an IPv4 address$/, () => 'A — адрес IPv4'],
    [/^AAAA: an IPv6 address$/, () => 'AAAA — адрес IPv6'],
    [/^(CNAME|NS): a host name$/, m => `${m[1]} — имя хоста`],
    [/^MX: /, () => 'MX — почтовый сервер и приоритет 0–65535'],
    [/^CAA: like /, () => 'CAA — вида 0 issue "letsencrypt.org"'],
    [/^SRV: weight port target$/, () => 'SRV — вес, порт и цель'],
    [/^(\S+) is in no zone on the Domains screen/, m => `${m[1]} нет ни в одной зоне раздела «Домены» — добавьте её зону с DNS-провайдером`],
    [/^zone (\S+) is managed by hand: DNS-01 needs a DNS provider$/, m => `Зона ${m[1]} ведётся вручную — для DNS-01 нужен DNS-провайдер`],
    [/^a \*\. name needs DNS-01$/, () => 'Имени с *. нужна проверка DNS-01'],
    [/^the certificate must cover (\S+)$/, m => `Сертификат должен включать имя ${m[1]}`],
    [/^the DNS-01 record (\S+) did not show up in 3 minutes$/, m => `Запись DNS-01 ${m[1]} не появилась за 3 минуты`],
    [/^the certificate is not PEM with DNS names$/, () => 'Сертификат — не PEM с именами DNS'],
    [/^subdomain registry: HTTP 409$/, () => 'Для этого IP уже выдано имя. Освободите его на прежней ноде или дождитесь окончания аренды.'],
    [/^subdomain registry: HTTP 429$/, () => 'Слишком много запросов поддоменов. Повторите позже.'],
    [/^first (?:configure trusted HTTPS on the installed IP|install a trusted certificate for the panel IP)$/, () => 'Сначала дождитесь доверенного HTTPS на IP сервера.'],
    [/^subdomain certificate: (.*), (?:restored IP|IP unchanged)$/, m => 'Сертификат для поддомена получить не удалось. Нода продолжает работать по IP.' + ' ' + ru(m[1])],
    [/^the certificate has expired$/, () => 'Срок сертификата истёк'],
    [/^the key is not a PEM private key$/, () => 'Ключ — не закрытый ключ PEM'],
    [/^the provider needs its token/, () => 'Нужен токен (для Namecheap — и пользователь API)'],
    [/^Namecheap: (.*)$/, m => `Namecheap: ${m[1]}`],
    [/^listen "(.*)": /, m => `«${m[1]}» — адрес вида :443 или 0.0.0.0:443`],
    [/^at least one front$/, () => 'Нужен хотя бы один фронт'],
    [/^the first web server \((.*)\) is the panel's own/, m => `Первый веб-сервер (${m[1]}) — свой у панели, он остаётся первым`],
    [/^request paths must differ$/, () => 'Пути запросов должны различаться'],
    [/^path "(.*)": /, m => `Путь «${m[1]}»: начинается с /, латиница, цифры, . _ ~ - /`],
    [/^relay (\S+): (.*)$/, m => `Ретранслятор ${m[1]}: ${m[2]}`],
    [/^loft-node did not start with the new node\.conf/, () => 'Нода не запустилась с новыми настройками — прежние возвращены'],
    [/^list name "(.*)": /, m => `Имя списка «${m[1]}»: строчная латиница, цифры, точка, дефис`],
    [/^Cloudflare is not reachable: (.*)$/, m => `Cloudflare недоступен: ${ru(m[1])}`],
    [/^unknown role$/, () => 'Такой роли нет'],
    [/^set a password or make an invitation$/, () => 'Задайте пароль или сделайте ссылку-приглашение'],
    [/^user (\S+) exists$/, m => `Пользователь ${m[1]} уже есть`],
    [/^you cannot switch off your own sign-in$/, () => 'Себе вход не выключить'],
    [/^you cannot delete yourself$/, () => 'Себя не удалить'],
    [/^the last owner cannot be removed or demoted$/, () => 'Последнего владельца нельзя удалить или понизить'],
    [/^the invitation is used or expired$/, () => 'Приглашение уже использовано или истекло'],
    [/^a role named "(.*)" exists$/, m => `Роль «${m[1]}» уже есть`],
    [/^(\S+) has this role: give them another one first$/, m => `Эта роль у ${m[1]} — сначала дайте другую`],
    [/^built-in roles stay$/, () => 'Встроенные роли не удаляются'],
    [/^role name: /, () => 'Название роли — от 1 до 40 знаков'],
    [/^no such user$/, () => 'Такого пользователя нет'],
    [/^login "(.*)": /, m => `Логин «${m[1]}»: строчная латиница, цифры, точка, дефис, подчёркивание`],
    [/^the service failed: (.*)$/, m => `служба упала: ${m[1]}`],
    [/^authorise this node in the network's controller$/, () => 'разрешите этот узел в контроллере сети'],
    [/^channel name "(.*)": /, m => `Имя «${m[1]}»: строчная латинская буква, затем строчные буквы, цифры или дефис, до 12 знаков`],
    [/^connection name: up to 40 characters$/, () => 'Имя подключения — до 40 знаков'],
    [/^a connection named "(.*)" exists$/, m => `Подключение «${m[1]}» уже есть`],
    [/^private key: /, () => 'Частный ключ — 44 знака base64'],
    [/^address: like /, () => 'Адрес в туннеле — вида 10.8.0.2/24'],
    [/^a WireGuard channel needs a peer$/, () => 'Каналу WireGuard нужен пир'],
    [/^peer (\d+): public key/, m => `Пир ${m[1]}: публичный ключ — 44 знака base64`],
    [/^peer (\d+): preshared key/, m => `Пир ${m[1]}: общий ключ — 44 знака base64`],
    [/^peer (\d+): allowed subnets/, m => `Пир ${m[1]}: разрешённые подсети, например 0.0.0.0/0`],
    [/^peer (\d+): (.*)$/, m => `Пир ${m[1]}: ${ru(m[2])}`],
    [/^"(.*)" is not host:port$/, m => `«${m[1]}» — не адрес:порт`],
    [/^(.*) overlaps the loft network (.*): pick another subnet$/, m => `${m[1]} пересекается с сетью loft ${m[2]} — выберите другую подсеть`],
    [/^SSTP requires an untagged segment$/, () => 'Для SSTP выберите основной сегмент без тега VLAN'],
    [/^SSTP needs a user name and a password$/, () => 'Для SSTP нужны имя пользователя и пароль'],
    [/^the \.ovpn line "(.*)" is set by the panel or not allowed: remove it$/, m => `Строку .ovpn «${m[1]}» задаёт панель или она запрещена — уберите её`],
    [/^OpenVPN configuration: /, () => 'Вставьте файл .ovpn (в нём должна быть строка remote)'],
    [/^OpenVPN login: /, () => 'Вход OpenVPN: и имя, и пароль — или ни того, ни другого'],
    [/^network ID: /, () => 'ID сети — 16 шестнадцатеричных знаков'],
    [/^proxy address: (.*)$/, m => `Адрес прокси: ${ru(m[1])}`],
    [/^server: (.*)$/, m => `Сервер: ${ru(m[1])}`],
    [/^UDP: direct, block/, () => 'UDP через прокси — только для SOCKS5'],
    [/^link: (.*)$/, m => `Ссылка: ${m[1]}`],
    [/^exit rules send traffic to this channel/, () => 'Правила выхода отправляют трафик в этот канал — сначала измените их'],
    [/^channel (\S+) uses it/, m => `Его использует канал ${m[1]} (при сбое или «подключаться через»)`],
    [/^channel (\S+) is not used for internet exit$/, m => `Канал ${m[1]} не используется для выхода в интернет`],
    [/^only WireGuard, OpenVPN and ZeroTier channels take incoming connections$/, () => 'Принимать входящие умеют только каналы WireGuard, OpenVPN и ZeroTier'],
    [/^zerotier-cli join: /, () => 'ZeroTier не подключился: установлен и запущен ли пакет ZeroTier-клиент?'],
    [/^Xray did not start/, () => 'Xray не запустился: установлен ли пакет Xray-клиент?'],
    [/^(\S+) did not start: (.*)$/, m => `${m[1]} не запустился: ${m[2]}`],
    [/^link check: (.*)$/, m => `проверка связи: ${ru(m[1])}`],
    [/^direct: no link$/, () => 'напрямую: нет связи'],
    [/^resolve (\S+): (.*)$/, m => `не удалось разрешить ${m[1]}: ${ru(m[2])}`],
    [/context deadline exceeded$/, () => 'нет ответа за отведённое время'],
    [/i\/o timeout$/, () => 'нет ответа за отведённое время'],
    [/connection timed out$/, () => 'нет ответа за отведённое время'],
    [/handshake timeout$/, () => 'TLS-рукопожатие не завершилось вовремя'],
    [/connection refused$/, () => 'соединение отклонено'],
    [/connection reset by peer$/, () => 'удалённая сторона сбросила соединение'],
    [/no route to host$/, () => 'нет маршрута до узла'],
    [/network is unreachable$|network unreachable$/, () => 'сеть недоступна'],
    [/no such host$/, () => 'имя не находится в DNS'],
    [/^no reply$/, () => 'нет ICMP-ответа'],
  ];
  const ru = msg => { for (const [re, f] of RU) { const m = String(msg).match(re); if (m) return f(m); } return msg; };

  /* Jobs: the node restarts during them and drops this very connection, so
     a failed poll is retried until the job ends (or 4 minutes pass). */
  // job() POSTs to path, gets back a job id, then polls /api/jobs/<id>.
  // It returns the job's result, or throws its error. onWait(true) is called
  // while the server cannot be reached, onWait(false) once it answers again.
  async function job(path, body, onWait) {
    const { job: id } = await api('POST', path, body);
    const until = Date.now() + 240e3;
    for (let n = 0; Date.now() < until; n++) {
      await sleep(n < 3 ? 700 : 1500);
      let j;
      try { j = await api('GET', '/api/jobs/' + id); } catch (e) { if (e.status === 404 || e.status === 401) throw e; onWait && onWait(true); continue; }
      onWait && onWait(false);
      if (j.state === 'done') return j.result || {};
      if (j.state === 'error') throw new Error(ru(j.error));
    }
    throw new Error('Сервер долго не отвечает — обновите страницу через минуту');
  }

  /* ── empty states: nothing on these screens talks to the server yet ── */
  const SOON = {
  };
  const empty = (k) => pageHead(SOON[k][0], '') + `<div class="empty"><div class="empty-ic">${ic('i-gear', 28)}</div><b>Раздел в разработке</b><p>${esc(SOON[k][1])}</p></div>`;

  // wrapViews swaps the mock's page functions in V for the live ones defined
  // in this file, and patches the few mock globals that read sample data
  // (overview, config editor check, search, Segments, login). It runs once,
  // at start-up, and only when the page is served by the panel.
  function wrapViews() {
    for (const k of Object.keys(SOON)) V[k] = () => empty(k);
    V.packages = packagesView;
    V.settings = settingsView;
    V.network = networkView;
    V.channels = channelsPage;
    MENU.find(g => g.id === 'net').items.push(['forward', 'Переадресация']);
    V.forward = forwardPage;
    V.adapters = addrsPage;
    V.addrs = addrsPage;
    S.prio = 'default';
    V.prio = prioPage;
    V['iface-priorities'] = prioPage;
    V.users = usersView;
    V.node = nodeView;
    V.domains = domainsView;
    V.invite = inviteView;
    FULL.invite = 1;
    window.renderMenu = renderMenuLive;
    V.mail = mailView;
    V.system = systemView;
    V.me = meView;
    window.pkgOn = n => !!(L.pk && Array.isArray(L.pk.packages) && L.pk.packages.some(p => PT[p.key] === n && p.installed));
    window.openPicker = () => { if (L.pk) { L.P.pick = null; L.P.q = ''; picker(); } };
    // EXTRA is the mock's per-member sample (client, traffic, last seen,
    // online). Empty it; any member not filled in by loadPresence reads as
    // "never seen, offline". NETS is the mock switch (Основная, alice-phone…):
    // wipe it so a down node never paints design ports.
    for (const k of Object.keys(EXTRA)) delete EXTRA[k];
    Object.setPrototypeOf(EXTRA, new Proxy({}, { get: () => ['loft', '0 / 0', 'никогда', 0] }));
    NETS.length = 0;
    Object.keys(APPLIED).forEach(k => delete APPLIED[k]);
    Object.keys(CFG).forEach(k => delete CFG[k]);

    // Overview: cards for the node, members, internet addresses, domains,
    // the server's load and recent events. Data: L.node (/api/node),
    // L.ov (/api/overview), L.dm (/api/domains), L.ev (/api/audit), L.wz.
    V.main = () => {
      const st = L.node && L.node.active, ov = L.ov || {}, nd = ov.node || {}, sv = ov.server || {}, w = L.wz || {};
      const all = NETS.flatMap(n => n.members);
      const dm = L.dm || { zones: [], certs: [], providers: [] };
      const nc = (dm.certs || []).find(c => c.id === 'node'), until = w.cert_until || (nc && nc.until);
      const cert = until ? untilCell(until, w.domain || nc?.names?.[0]) : pill('самоподписанный', 'warn');
      const dnsNames = [];
      for (const p of dm.providers || []) {
        const n = (DNSK[p.kind] || [])[0] || p.kind;
        if (n && !dnsNames.includes(n)) dnsNames.push(n);
      }
      if ((dm.zones || []).some(z => z.provider === 'manual') && !dnsNames.includes('Вручную')) dnsNames.push('Вручную');
      const certRows = (dm.certs || []).slice(0, 4).map(c => `<div><dt class="mono">${esc((c.names || []).join(', ') || '—')}</dt><dd>${untilCell(c.until, c.names?.[0])}</dd></div>`).join('');
      const emptyDom = !(dm.zones || []).length && !(dm.certs || []).length;
      const domBody = emptyDom
        ? `<p class="hint" style="margin:0 0 16px">Зон нет. Добавьте домен, чтобы панель вела его записи.</p>${L.can('domains') ? `<button class="btn" type="button" onclick="go('domains')">${ic('i-plus')}Добавить домен</button>` : ''}`
        : `<dl class="kv">${certRows}${dnsNames.length ? `<div><dt>DNS</dt><dd>${esc(dnsNames.join(', '))}</dd></div>` : (dm.zones || []).length ? `<div><dt>Зоны</dt><dd class="num">${dm.zones.length}</dd></div>` : ''}</dl>`;
      const host = (nd.advertise || '').replace(/^https?:\/\//, '').replace(/\/.*$/, '');
      const ips = (ov.addrs || []).map(a => ({ ...a, ip: a.addr.split('/')[0] }));
      const v4 = ips.filter(a => !a.ip.includes(':')), v6 = ips.filter(a => a.ip.includes(':'));
      const main4 = v4.find(a => a.primary) || v4[0], more4 = v4.filter(a => a !== main4 && !a.channel), chans = ips.filter(a => a.channel);
      const kv = (k, v, c = '') => `<div><dt>${k}</dt><dd${c ? ` class="${c}"` : ''}>${v}</dd></div>`;
      const gb = b => (b / 1073741824).toFixed(b < 10737418240 ? 1 : 0);
      const ev = L.ev || [];
      return pageHead('Обзор', 'Состояние сервера и ноды loft. Карточки ведут в разделы.') +
        `<p class="hint" role="status">${L.ovStale ? 'Не удалось обновить данные. ' : ''}${L.ovAt ? 'Обновлено: ' + esc(L.ovAt.toLocaleString()) : ''}</p><div class="cards">` + `
        <section class="card"><div class="card-h"><h2>Нода loft</h2>${!st ? pill('нет данных') : st === 'active' ? pill('работает', 'ok') : pill(st, 'warn')}${L.can('node', 1) ? '<a href="#node" style="margin-left:auto">Подробно</a>' : ''}</div>
          <dl class="kv">${kv('Роль', esc(nd.role || '—'))}${kv('Адрес', esc(host || '—'), 'mono')}${kv('Слушает', esc(nd.listen || '—'), 'mono')}${kv('Фронты', esc((nd.fronts || []).join(', ') || 'get'))}
          ${kv('Прочий трафик', esc((nd.decoy || []).join(', ') || 'не пересылается'), 'mono')}${kv('Сертификат', cert)}${kv('Версия', esc(L.node && L.node.version || '—'))}${kv('Работает с', esc(since(L.node && L.node.since)))}</dl></section>
        <section class="card"><div class="card-h"><h2>Участники сети</h2><a href="#members" style="margin-left:auto">Все</a></div>
          <div style="display:flex;gap:32px;margin-bottom:16px"><div><div class="big num">${all.filter(m => m.authorized).length}</div><div class="mute">включено</div></div><div><div class="big num">${all.filter(m => (EXTRA[m.id] || [])[3]).length}</div><div class="mute">в сети</div></div><div><div class="big num">${all.filter(m => !m.authorized).length}</div><div class="mute">выключено</div></div></div>
          ${L.can('members') ? `<button class="btn pri" type="button" onclick="openMember('new')">${ic('i-plus')}Добавить участника</button>` : ''}</section>
        <section class="card"><div class="card-h"><h2>Интернет</h2>${L.can('network', 1) ? '<a href="#adapters" style="margin-left:auto">Подробно</a>' : ''}</div>
          <dl class="kv">${kv('Основной IP', esc(main4 ? main4.ip : '—'), 'mono')}${more4.length ? kv('Доп. IP', esc(more4.map(a => a.ip).join(', ')), 'mono') : ''}${v6.length ? kv('IPv6', esc(v6.filter(a => !a.channel).map(a => a.ip).join(', ') || '—'), 'mono') : ''}${chans.map(a => kv('Канал «' + esc(a.channel) + '»', esc(a.ip), 'mono')).join('')}</dl></section>
        ${L.can('domains', 1) ? `<section class="card"><div class="card-h"><h2>Домены</h2><a href="#domains" style="margin-left:auto">Все</a></div>${waitingForName(w)}${domBody}</section>` : ''}
        <section class="card"><div class="card-h"><h2>Сервер</h2><span class="mute" style="margin-left:auto">${esc([sv.os, sv.arch].filter(Boolean).join(' · '))}</span></div>
          <dl class="kv">${kv('CPU', sv.mem_total ? Math.round(sv.cpu) + '%' : '—', 'num')}${kv('Память', sv.mem_total ? gb(sv.mem_used) + ' / ' + gb(sv.mem_total) + ' ГБ' : '—', 'num')}${kv('Диск', sv.disk_size ? gb(sv.disk_used) + ' / ' + gb(sv.disk_size) + ' ГБ' : '—', 'num')}
          ${kv(!sv.hours || sv.hours >= 23.5 ? 'Трафик за сутки' : 'Трафик за ' + Math.max(1, Math.round(sv.hours || 0)) + ' ч', sv.hours ? '↓ ' + gb(sv.rx) + ' ГБ · ↑ ' + gb(sv.tx) + ' ГБ' : '—', 'num')}</dl></section>
        ${L.can('users', 1) ? `<section class="card"><div class="card-h"><h2>События</h2><a href="#users" style="margin-left:auto" onclick="S.tab.users='log'">Журнал</a></div>
          ${ev.slice(0, 5).map(x => `<div class="ev"><time>${when2(x.at || x.time)}</time><span><b>${esc(whoText(x.user))}</b> ${esc(opText(x))}</span></div>`).join('') || '<p class="mute" style="margin:0">Событий пока нет.</p>'}</section>` : ''}
      </div>`;
    };
    // Every edit has its own check. A late reply cannot validate a newer value.
    window.cfgInput = el => {
      clearTimeout(L._cc);
      const draft = L.draft = { text: el.value, pending: true };
      $('#cfgLn').innerHTML = draft.text.split('\n').map((_, i) => `<span>${i+1}</span>`).join('\n');
      $('#cfgSt').textContent = 'Проверяю…';
      window.I18N?.apply($('#cfgSt'));
      $('.cfg').classList.remove('bad');
      refreshPend();
      L._cc = setTimeout(async () => {
        let r;
        try { r = await api('POST', '/api/network/check?model=1', { text: draft.text }); }
        catch (e) { r = { error: e.message }; }
        if (L.draft !== draft) return;
        draft.pending = false;
        if (r.ok && r.model) {
          const old = curNet();
          const n = networkModel(r.model);
          APPLIED[n.id] = APPLIED[old.id];
          NETS[0] = n; S.net = n.id;
          if (draft.text === L.source) L.draft = null;
        } else {
          draft.err = networkError(r.error);
        }
        if ($('#cfgTx')) {
          const e = draft.err;
          $('#cfgSt').textContent = e ? (e.line ? `строка ${e.line}: ` : '') + e.msg : 'Схема обновлена.';
          $('.cfg').classList.toggle('bad', !!e);
          if (e?.line) $('#cfgLn').children[e.line-1]?.classList.add('e');
          refreshPend();
          window.I18N?.apply($('#cfgSt'));
        } else if (['members','segments'].includes(S.route)) render();
        document.querySelectorAll('button[onclick="applyAll()"]').forEach(b => b.disabled = !!applyDisabled());
      }, 350);
    };
    // search: what this role may see, from live data (loaded on first open)
    window.searchItems = () => {
      const o = [];
      for (const g of MENU) for (const [k, t, pkg] of g.items) if ((!pkg || pkgOn(pkg)) && L.can(netRight(k), 1)) o.push({ g: 'Разделы', t, go: () => go(k) });
      o.push({ g: 'Разделы', t: 'Личный кабинет', go: () => go('me') });
      if (L.can('members', 1)) NETS.forEach(n => n.members.forEach(m => o.push({ g: 'Участники сети', t: m.id, s: m.name || '', go: () => goThen('members', () => openMember(m.id)) })));
      if (L.ch) L.ch.channels.forEach(c => o.push({ g: 'Внешние каналы', t: c.title || c.name, s: c.name, go: () => goThen('channels', () => L.openChan(c.name)) }));
      if (L.dm) L.dm.zones.forEach(z => o.push({ g: 'Домены', t: z.name, go: () => go('domains/' + z.name) }));
      if (L.ml) L.ml.boxes.forEach((b, i) => o.push({ g: 'Почта', t: b.address, go: () => { L.mlDom = b.address.split('@')[1]; goThen('mail', () => L.openBox(i)); } }));
      if (L.us) L.us.users.forEach(u => o.push({ g: 'Пользователи', t: u.login, s: u.name || '', go: () => goThen('users', () => L.openUser(u.login)) }));
      if (L.pk) L.pk.packages.forEach(p => o.push({ g: 'Пакеты', t: PT[p.key] || p.key, s: p.installed ? 'установлен' : '', go: () => go('packages') }));
      return o;
    };
    // Opening search loads the lists it searches that are not loaded yet
    // (only those the role may see), then redraws the results.
    const openSearch0 = window.openSearch;
    window.openSearch = () => {
      openSearch0();
      const want = [[!L.ch && L.can('network', 1), loadChannels], [!L.dm && L.can('domains', 1), loadDomains], [!L.ml && L.can('mail', 1) && pkgOn('Почтовый сервер'), loadMail], [!L.us && L.can('users', 1), loadUsers], [!L.pk && L.can('packages', 1), loadPackages]].filter(x => x[0]);
      if (want.length) Promise.allSettled(want.map(x => x[1]())).then(() => { if ($('#sq')) searchDraw(); });
    };
    const segments = V.segments;
    V.segments = () => L.repair ? pageHead('Сегменты сети', '') + pendNet() + segConf(curNet()) : segments()
      .replace(/<button type="button" class="btn" onclick="openNet\('new'\)">[^]*?<\/button>/, ''); // the node holds one network
    V.setup = wizardView;
    const login = V.login; // the mock's sample name → this server's
    V.login = () => login().replace('<span>vpn.example.net</span>', `<span>${esc(location.hostname)}</span>`);
  }

  /* ── sign-in ── */
  window.submitLogin = async (f) => {
    const btn = f.querySelector('button[type=submit]');
    btn.disabled = true;
    try {
      await signedIn(await api('POST', '/api/login', { login: f.querySelector('#lg1').value.trim(), password: f.querySelector('#lg2').value, remember: !!(f.querySelector('#lgRemember') && f.querySelector('#lgRemember').checked) }));
    } catch (e) {
      toast(e.message);
    } finally { btn.disabled = false; }
  };
  // systemd ActiveEnterTimestamp "Tue 2026-10-20 10:22:29 UTC" → local time
  const since = v => { const m = String(v || '').match(/(\d{4}-\d{2}-\d{2}) (\d{2}:\d{2}:\d{2}) (UTC|[+-]\d{2,4})?/); if (!m) return v || '—'; const d = new Date(m[1] + 'T' + m[2] + (m[3] === 'UTC' || !m[3] ? 'Z' : m[3].length === 3 ? m[3] + ':00' : m[3])); return isNaN(d) ? v : d.toLocaleString(LOC(), { dateStyle: 'short', timeStyle: 'short' }); };
  L.since = since;
  const showHost = () => { const h = $('.hdr-host'); if (h) h.textContent = (L.info && L.info.host) || location.hostname; };
  // signedIn runs after a login (or a live session found at start-up). me is
  // the /api/login or /api/me answer (login, role, csrf token); st is the
  // start-up state, when known. An owner whose setup wizard is not finished
  // is sent back into it; everyone else lands on the page from the address.
  async function signedIn(me, st) {
    L.me = me; L.csrf = me.csrf; L.pk = null; L.fw = null;
    const service = /^service[/]([a-zA-Z0-9_-]{1,64})[/]([a-f0-9]{64})$/.exec(L.want);
    if (service) {
      L.want = '';
      try {
        const grant = await api('POST', '/api/forward/grant', { id: service[1], proof: service[2] });
        location.replace(grant.url);
        return;
      } catch (e) { toast(e.message); }
    }
    S.ver = me.version || st?.version || '';
    L.portActivity = !!(st?.port_activity ?? me.port_activity);
    const packages = loadPackages(); // the menu shows Mail only with the mail server
    $('#userBtn').textContent = me.login + ' · ' + ({ owner: 'владелец', operator: 'оператор', viewer: 'наблюдатель' }[me.role] || me.role_name || me.role);
    await Promise.all([loadData(), packages]);
    if (!L.me) return; // the session expired during startup
    const needsSetup = L.wz ? !L.wz.done : st?.wizard !== false;
    if (me.role === 'owner' && needsSetup) {
      // Resume at the first step not done yet (names, certificate, member).
      const w = L.wz || {};
      const certs = hasCerts(w);
      S.wz.step = w.members > 0 ? 5 : w.install_ip && w.domain === w.install_ip ? 2 : certs ? 4 : w.domain ? 3 : 2;
      go('setup'); render(); return;
    }
    // The section asked for in the address, once signed in.
    const w0 = (L.want || '').split('/')[0], want = w0 && V[w0] && !FULL[w0] ? L.want : 'main';
    L.want = '';
    go(want);
    if (L.can("system", 1)) resumeRestore();
    if (location.hash.slice(1) === want) render();
  }
  window.goLogout = async () => {
    try { await api('POST', '/api/logout', {}); } catch (e) { /* already out */ }
    location.replace('#login'); location.reload();
  };
  window.goOut = window.goLogout;
  document.querySelectorAll('[onclick="go(\'login\')"]').forEach(b => b.setAttribute('onclick', 'goLogout()'));

  /* ── data ── */
  // The overview's numbers (/api/overview) and the recent change log
  // (/api/audit, only for roles that may see Users).
  async function loadOverview() {
    const [ov, ev, node] = await Promise.allSettled([
      api('GET', '/api/overview'),
      L.can('users', 1) ? api('GET', '/api/audit') : Promise.resolve([]),
      api('GET', '/api/node')
    ]);
    L.ovStale = [ov, ev, node].some(r => r.status === 'rejected');
    if (ov.status === 'fulfilled') L.ov = ov.value;
    if (ev.status === 'fulfilled') L.ev = ev.value || [];
    if (node.status === 'fulfilled') L.node = node.value;
    if (!L.ovStale) L.ovAt = new Date();
  }
  // Hydrate omitted Go fields once. Keep the original text separately for
  // review and submission, including comments and whitespace.
  function networkModel(n) {
    for (const k of ['members','vlans','rules','listen','routes']) n[k] ||= [];
    for (const s of [n, ...n.vlans]) {
      s.dns ||= {}; s.dns.servers ||= []; s.dns.upstream ||= [];
    }
    for (const m of n.members) {
      m.ip ||= ''; m.vlan ||= 0; m.tagged ||= []; m.tags ||= []; m.name ||= m.id;
      m.proto = Array.isArray(L.mp?.[m.id]) ? L.mp[m.id] : ['loft'];
    }
    for (const r of n.rules) {
      r.dport ||= []; r.src ||= ''; r.dst ||= ''; r.proto ||= '';
    }
    n.session ||= {};
    return n;
  }
  function networkError(error) {
    const m = /^line (\d+): (.*)$/.exec(error || '');
    return { line: m ? +m[1] : 0, msg: ru(m ? m[2] : error || 'Сеть не прочитана') };
  }
  function installNetwork(file) {
    clearTimeout(L._cc);
    L.draft = null; L.moves = {}; L.repair = false;
    L.source = file.text; L.sha = file.sha256;
    NETS.length = 0;
    for (const key of Object.keys(APPLIED)) delete APPLIED[key];
    if (!file.text) return;
    let n = file.check?.model;
    if (!n) {
      L.repair = true;
      L.draft = { text: file.text, err: networkError(file.check?.error) };
      n = { id: 'network', cidr: '' };
    }
    NETS.push(networkModel(n)); S.net = n.id;
    APPLIED[n.id] = renderConf(n);
  }

  // The server parses network.conf. L.source retains its exact text, while
  // APPLIED tracks the baseline of the editable graphical representation.
  async function loadData() {
    // Issue independent reads together; the overview is not needed to draw
    // the switch. Refresh it in the background on a direct link to Segments.
    const initial = Promise.allSettled([
      api('GET', '/api/network?model=1'),
      L.me && L.me.role === 'owner' ? api('GET', '/api/wizard') : null,
      api('GET', '/api/members/proto'), loadPresence()
    ]);
    const secondary = Promise.all([loadOverview(), L.can('domains', 1) ? loadDomains() : Promise.resolve()]);
    const [net, wz, proto] = await initial;
    if (wz.status === 'fulfilled' && wz.value) { L.wz = wz.value; L.info = wz.value.node || null; }
    showHost();
    if (proto.status === 'fulfilled') L.mp = proto.value?.members || {};
    else L.mp ||= {};
    if (net.status === 'fulfilled') installNetwork(net.value);
    else toast('Сеть ноды не прочитана: ' + net.reason.message);
    if (window.loftBoot && L.want?.split('/')[0] === 'segments') {
      secondary.then(() => {
        if (L.me && S.route === 'main' && !$('#dlgRoot').firstChild) render();
      });
    } else await secondary;
    render();
  }

  // The text editor owns its draft until explicit Apply or Revert. A
  // switch or dialog may only start from a clean, idle network.
  function canEditNetwork() {
    if (!L.saving && !L.issuing && !L.draft && !changed().length) return true;
    toast(L.saving || L.issuing ? 'Применяю…' : 'Сначала примените или отмените черновик сети');
    return false;
  }
  async function applyNow() {
    const n = curNet();
    if (!n || applyDisabled() || L.issuing) return false;
    if (!changed().length) return true;
    const draft = L.draft, text = netAfter(n);
    L.saving = true;
    if ($('#cfgTx')) $('#cfgTx').readOnly = true;
    try {
      const r = await job('/api/network/apply', { text, expect: L.sha, vlan_moves: L.moves });
      L.sha = r.sha256; L.source = r.text;
      APPLIED[n.id] = renderConf(n);
      if (L.draft === draft) L.draft = null;
      L.repair = false; L.moves = {};
      // The helper also updated any exit rules belonging to changed VLANs.
      L.ch = null; chAt = 0;
      api('GET', '/api/node').then(s => { L.node = s; }).catch(() => {});
      return true;
    } catch (e) { toast(e.message); return false; }
    finally { L.saving = false; }
  }
  async function commitNet(okMsg) {
    const ok = await applyNow();
    if (ok && okMsg) toast(okMsg);
    render();
    return ok;
  }
  function afterNet(name) {
    const fn = window[name];
    if (!fn) return;
    window[name] = function (...args) {
      if (!canEditNetwork()) {
        if (name === 'setMemberAuth') render();
        return;
      }
      const before = renderConf(curNet());
      const id = args[0];
      const target = name === 'saveSeg' && id ? Number($('#sgVid').value) : 0;
      fn.apply(this, args);
      const n = curNet();
      if (renderConf(n) === before) return;
      if (target && target !== id && n.vlans.some(v => v.id === target) && !n.vlans.some(v => v.id === id)) {
        L.moves = { [id]: target };
      }
      return commitNet('Сохранено');
    };
  }
  for (const name of ['saveNet','saveVlan','addSeg','saveSeg','saveRule','mvRule','dropRule',
    'bulkAuth','bulkVlan','cellVlan','joinSeg','setJoin','renameSeg','setMemberAuth']) afterNet(name);

  const deleteSegment = window.delVlan;
  window.delVlan = id => {
    if (!canEditNetwork()) return;
    const n = curNet(), members = n.members.filter(m => portNetworks(m).includes(id));
    const rules = n.rules.filter(r => r.src_vlan === id || r.dst_vlan === id);
    // Preview the same allocations as delVlan, without touching live state.
    const preview = { ...n, vlans: n.vlans.filter(v => v.id !== id), members: n.members.map(m => ({ ...m })) };
    const changes = [];
    for (const m of preview.members) {
      if (!portNetworks(m).includes(id)) continue;
      const before = m.ip;
      removeSegment(preview, m, id);
      if (before !== m.ip) changes.push(`<li>${esc(m.id)} · ${esc(before || '—')} → ${esc(m.ip || '—')}</li>`);
    }
    dialog(`Удалить сегмент VLAN ${id}?`, 'Порты без тега перейдут в основной сегмент. На остальных портах удалится только этот VLAN. Связанные правила выхода будут удалены.',
      `<p>Участников: ${members.length} · Правил доступа: ${rules.length}</p><ul>${changes.join('')}</ul>`,
      `<button type="button" class="btn danger" onclick="LIVE.deleteSegment(${id})">Удалить сегмент</button><button type="button" class="btn" onclick="closeDlg()">Отмена</button>`);
  };
  L.deleteSegment = id => {
    if (!canEditNetwork()) return;
    deleteSegment(id);
    return commitNet('Сохранено');
  };
  const deleteMember = window.delMember;
  window.delMember = async id => {
    if (!canEditNetwork()) return;
    deleteMember(id);
    if (!await commitNet('Участник удалён')) return;
    if (L.mp) delete L.mp[id];
    api('POST', '/api/members/proto', { id, delete: true }).catch(e => toast(e.message));
  };
  window.applyAll = async () => {
    if (applyDisabled() || L.issuing) return;
    closeDlg();
    toast('Применяю…');
    await commitNet('Применено: нода перечитала сеть, переподключились только затронутые участники');
  };
  window.revertAll = async () => {
    if (L.saving || L.issuing) return;
    const draft = L.draft;
    try {
      const current = await api('GET', '/api/network?model=1');
      if (L.draft !== draft || L.saving) return;
      installNetwork(current); render();
      toast('Черновик сброшен к тому, что работает');
    } catch (e) { toast(e.message); }
  };

  /* a new member from the Members screen: real key, then apply so the node
     and the next page load both keep the row (draft-only vanished on sign-in). */
  const saveMember0 = window.saveMember;
  async function saveMemberProto(id, proto) {
    const [, m] = findMember(id);
    try {
      const r = await api('POST', '/api/members/proto', { id, proto });
      L.mp = r.members || {};
      if (m) m.proto = L.mp[id] || ['loft'];
      return true;
    } catch (e) {
      if (m) m.proto = L.mp?.[id] || ['loft'];
      render();
      toast(e.message);
      return false;
    }
  }
  window.saveMember = async (id) => {
    if (!canEditNetwork() || !validMemberIP()) return;
    if (id) {
      const before = (L.mp && L.mp[id]) || [];
      const proto = typeof readProto === 'function' ? readProto(findMember(id)[1] || { id }) : [];
      saveMember0(id);
      if (!await applyNow() || !await saveMemberProto(id, proto)) return;
      render();
      toast('Сохранено');
      if (proto.some(p => p !== 'loft' && !before.includes(p))) {
        await L.viewKey(id);
      }
      return;
    }
    const nid = $('#m2').value.trim();
    if (findMember(nid)[1]) { toast('Такой участник уже есть'); return; }
    const proto = typeof readProto === 'function' ? readProto({ id: nid }) : [];
    let k;
    L.issuing = true;
    try { k = await api('POST', '/api/members/key', { id: nid, proto }); } catch (e) { toast(e.message); return; }
    finally { L.issuing = false; }
    if (!$('#m2') || $('#m2').value.trim() !== nid || !canEditNetwork() || !validMemberIP()) return;
    saveMember0(null);
    const [, m] = findMember(nid);
    if (!m) return;
    m.key_sha256 = k.key_sha256;
    toast('Применяю…');
    const ok = await applyNow();
    if (ok && !await saveMemberProto(nid, proto)) return;
    if (ok && proto.some(p => p !== 'loft')) { render(); await L.viewKey(nid); return; }
    render();
    showKey(nid, k, ok ? 'Нода уже пускает этот ключ.' : 'После «Применить» нода начнёт пускать этот ключ.');
  };
  // Only render one secret at a time. Keep download data scoped to this dialog.
  function showKey(id, k, note) {
    const kinds = ['loft', 'vless', 'trojan', 'ss', 'sstp'].filter(p => p === 'loft' || k[p]);
    const labels = { loft: 'Loft', vless: 'VLESS', trojan: 'Trojan', ss: 'Shadowsocks', sstp: 'SSTP' };
    const tabs = kinds.length < 2 ? '' : '<div class="seg key-tabs" role="group" aria-label="Протокол">' +
      kinds.map(p => `<button type="button" data-kind="${p}">${labels[p]}</button>`).join('') + '</div>';
    dialog('Ключ участника ' + esc(id), note, `${tabs}<div id="memberModes" class="seg key-tabs" role="group" aria-label="Режим подключения" hidden>
      <button type="button" data-mode="member">Участник сети</button>
      <button type="button" data-mode="proxy">Прокси</button>
      </div><div id="memberProfile"></div>`, '<button class="btn pri" type="button" onclick="closeDlg()">Готово</button>');
    const box = $('#memberProfile');
    if (!box) return;
    const body = box.parentElement, modes = $('#memberModes');
    let kind = 'loft', mode = 'member';
    function drawKey() {
      const native = kind === 'loft', available = k.member_profiles?.[kind];
      modes.hidden = native || !available;
      const member = native || (available && mode === 'member');
      const current = native ? k : member ? available : { link: k[kind], qr: k[kind + '_qr'], file: k[kind + '_file'] };
      for (const b of body.querySelectorAll('[data-kind],[data-mode]')) {
        const on = b.dataset.kind ? b.dataset.kind === kind : b.dataset.mode === mode;
        b.classList.toggle('on', on);
        b.setAttribute('aria-pressed', String(on));
      }
      const vpn = kind === 'sstp' ? new URL(current.link) : null;
      const hint = vpn ? 'Импортируйте ссылку в Loft или введите данные в SSTP-клиенте. Один логин поддерживает одно подключение. Входящие соединения регулируются правилами сети.'
        : native ? 'Откройте приложение loft на устройстве и отсканируйте код или вставьте ссылку.'
        : member ? 'Импортируйте профиль в обновлённый Loft. Устройство принимает входящие подключения по правилам сети.'
        : 'Для стороннего приложения. Устройство может открывать соединения, но не принимает новые входящие подключения.';
      const title = native ? 'Ссылка для приложения loft' : (member ? 'Loft · ' : '') + labels[kind];
      box.innerHTML = (current.link ? `<div class="key-grid">${qrButton(current.qr)}
        <div class="key-copy"><div class="dlg-sec" style="margin:0">${title}</div>
        <p class="hint" style="margin:0">${hint}</p>${uriBox(esc(current.link), 'klink')}
        <div class="acts" style="margin:0"><button class="btn sm pri" type="button" onclick="LIVE.copy('#klink')">Копировать ссылку</button>
        ${current.file ? `<button class="btn sm" type="button" data-profile-download>${ic('i-down', 16)}Скачать .loft</button>` : ''}</div></div></div>` : '') +
        (native ? `<div class="dlg-sec">Ключ</div>${uriBox(esc(k.key), 'kkey')}<div class="acts" style="margin:0"><button class="btn sm" type="button" onclick="LIVE.copy('#kkey')">Копировать ключ</button></div>` : '');
      if (vpn) {
        const credentials = [['Сервер', vpn.host], ['Логин', decodeURIComponent(vpn.username)], ['Пароль', decodeURIComponent(vpn.password)]];
        box.insertAdjacentHTML('beforeend', '<dl class="kv sstp-account">' + credentials.map(([label, value], i) =>
          `<div><dt>${label}</dt><dd><code id="sstp-${i}">${esc(value)}</code> <button type="button" class="btn sm" onclick="LIVE.copy('#sstp-${i}')">Копировать</button></dd></div>`).join('') + '</dl>');
      }
      const download = box.querySelector('[data-profile-download]');
      if (download) download.onclick = () => L.download(id + (native ? '' : '-' + kind) + '.loft', current.file);
    }
    for (const b of body.querySelectorAll('[data-kind]')) b.onclick = () => { kind = b.dataset.kind; drawKey(); };
    for (const b of modes.querySelectorAll('[data-mode]')) b.onclick = () => { mode = b.dataset.mode; drawKey(); };
    drawKey();
  }
  // Show an existing member's key again: the panel reads it from the node's
  // members.keys each time and keeps no copy of its own.
  window.showStoredKey = id => L.viewKey(id);
  L.viewKey = async id => {
    let k;
    try { k = await api('GET', '/api/members/key?id=' + encodeURIComponent(id)); } catch (e) { toast(e.message); return; }
    showKey(id, k, 'Ключ хранится на ноде — его можно показать снова.');
  };
  // Reissue: POST /api/members/key makes a new key for the member, then the
  // apply puts it into members.keys; the old key stops working.
  window.reissueKey = id => L.reissue(id);
  L.reissue = id => dialog('Перевыпустить ключ?', 'Новый ключ заменит сохранённый и сразу применится на ноде. Старый перестанет действовать.', '',
    `<button class="btn danger" type="button" onclick="LIVE.reissueGo('${esc(id)}')">Перевыпустить</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>`);
  L.reissueGo = async id => {
    if (!canEditNetwork()) return;
    closeDlg(); L.issuing = true;
    let k;
    try { k = await api('POST', '/api/members/key', { id }); } catch (e) { toast(e.message); return; }
    finally { L.issuing = false; }
    if (!canEditNetwork()) return;
    const [, m] = findMember(id);
    if (m) m.key_sha256 = k.key_sha256;
    toast('Применяю…');
    const ok = await applyNow();
    render();
    if (ok && m?.proto?.some(p => p !== 'loft')) { await L.viewKey(id); return; }
    showKey(id, k, ok ? 'Нода уже пускает новый ключ, старый больше не действует.' : 'После «Применить» нода начнёт пускать новый ключ, старый перестанет действовать.');
  };
  // The page is served by the panel itself, so a blob link downloads normally.
  L.download = (name, text) => {
    const a = document.createElement('a');
    a.href = URL.createObjectURL(new Blob([text], { type: 'application/x-yaml' }));
    a.download = name.replace(/[^A-Za-z0-9._-]+/g, '-');
    document.body.appendChild(a); a.click(); a.remove();
    setTimeout(() => URL.revokeObjectURL(a.href), 1000);
  };
  L.copy = (sel) => {
    const el = $(sel);
    const t = el ? ([...el.childNodes].filter(n => n.nodeType === 3).map(n => n.textContent).join('').trim() || el.value || el.textContent.trim()) : '';
    navigator.clipboard.writeText(t).then(() => toast('Скопировано'), () => toast('Выделите и скопируйте вручную'));
  };

  /* ── packages: the catalog lives in loft-panel-adm; titles and notes come
     from the mock's PKG table. The job runs in its own unit on the server,
     so it goes on when this page or the panel restarts. ── */
  const PT = { node: 'Нода loft', nginx: 'Веб-сервер', sstp: 'SSTP-клиент', 'sstp-server': 'Сервер SSTP', mtproto: 'Прокси Telegram MTProto', vless: 'Сервер VLESS', trojan: 'Сервер Trojan', ss: 'Сервер Shadowsocks', wireguard: 'WireGuard-клиент', openvpn: 'OpenVPN-клиент', zerotier: 'ZeroTier-клиент', fail2ban: 'fail2ban', proxy: 'Прокси-клиент', xray: 'Xray-клиент', mail: 'Почтовый сервер', antispam: 'Антиспам', webmail: 'Веб-почта' };
  // what needs what (the catalog's Requires)
  const PREQ = { antispam: 'mail', webmail: 'mail' };
  const deps = k => Object.keys(PREQ).filter(d => PREQ[d] === k);
  const PG = { base: 'Основа', proto: 'Серверы протоколов', vpn: 'VPN-клиенты · вышестоящие каналы', mail: 'Почта', protect: 'Защита' };
  const pTitle = k => PT[k] || k;
  const pNote = k => ((PKG.find(p => p[0] === PT[k]) || [])[1] || '');
  // A Debian version "1:2.6.12-1~deb12u1" shown as the upstream "2.6.12".
  const upstream = v => String(v || '').replace(/^\d+:/, '').replace(/-[^-]*$/, '');
  const owner = () => L.me && L.me.role === 'owner';
  L.pk = null; L.upd = null;
  const jobRunning = () => !!(L.pk && L.pk.job && L.pk.job.state === 'running');

  // The package list with the current job (/api/packages) and the release
  // update state (/api/update). A running job found here is followed.
  // A render and a hash change may request the same page in the same tick.
  // Never start another request just because a failed read redrew the page.
  const reads = new Map(), readErrors = new Map();
  function readPage(key, request) {
    if (reads.has(key)) return reads.get(key);
    readErrors.delete(key);
    const task = request().catch(e => readErrors.set(key, e.message || String(e)))
      .finally(() => reads.delete(key));
    reads.set(key, task);
    return task;
  }
  function loadMessage(key) {
    if (!readErrors.has(key)) return '<p class="mute">Загружаю…</p>';
    return `<p role="alert">` + esc(readErrors.get(key)) +
      `</p><button class="btn" type="button" onclick="LIVE.retryPage('${key}')">Повторить</button>`;
  }
  L.retryPage = key => { readErrors.delete(key); render(); };
  function pendingPage(key, title, load) {
    if (!readErrors.has(key)) {
      load().then(() => { if (S.route === key) render(); });
    }
    return pageHead(title, '') + loadMessage(key);
  }

  function loadPackages() { return readPage('packages', readPackages); }
  async function readPackages() {
    const [pk, up] = await Promise.allSettled([api('GET', '/api/packages'), api('GET', '/api/update')]);
    if (pk.status === 'fulfilled') L.pk = pk.value; else throw new Error('Пакеты не прочитаны: ' + pk.reason.message);
    if (up.status === 'fulfilled') L.upd = up.value;
    if (jobRunning()) watchJob();
  }
  L.loadPackages = loadPackages;
  // Opening Packages or Settings always reads the server again.
  // The same goes for the other live screens: each route reloads its own data
  // when the address changes to it, then redraws if the user is still there.
  window.addEventListener('hashchange', () => {
    if (location.hash === '#packages' && L.me) loadPackages().then(() => { if (S.route === 'packages') render(); });
    if ((S.route === 'channels' || S.route === 'network') && L.me) loadChannels().then(() => { if (S.route === 'channels' || S.route === 'network') render(); });
    if ((S.route === 'adapters' || S.route === 'addrs') && L.me) loadNet().then(() => { if (S.route === 'adapters' || S.route === 'addrs') render(); });
    if (S.route === 'iface-priorities' && L.me) loadChannels().then(() => { if (S.route === 'iface-priorities') render(); });
    if (S.route === 'domains' && L.me) loadDomains().then(() => { if (S.route === 'domains') render(); });
    if (location.hash === '#node' && L.me) loadNode().then(() => { if (S.route === 'node') render(); });
    if (L.me) refreshStatus();
    if (location.hash === '#system' && L.me && L.sy) loadSystem().then(() => { if (S.route === 'system') render(); });
    if (location.hash === '#mail' && L.me && L.ml) loadMail().then(() => Promise.all([loadMailDNS(), loadMailStats()])).then(() => { if (S.route === 'mail') render(); });
    if (S.route === 'me' && L.me) { L.my = null; render(); }
    if (location.hash === '#users' && L.me) { L.sess = L.log = null; loadUsers().then(() => { if (S.route === 'users') render(); }); }
    if (location.hash === '#settings' && L.me && L.can('settings', 1)) loadSettings().then(() => { if (S.route === 'settings') render(); });
  });

  const verb = { install: 'установка', remove: 'удаление', upgrade: 'обновление' };
  const cap = s => s.charAt(0).toUpperCase() + s.slice(1);
  function jobWhat(j) {
    if (j.kind === 'update') return `Обновление до ${esc(j.tag || '')}`;
    if (j.kind === 'backup') return 'Резервная копия';
    if (j.kind === 'restore') return 'Восстановление из копии';
    const p = j.plan || {}, parts = [];
    for (const k of ['remove', 'install', 'upgrade']) if ((p[k] || []).length) parts.push(verb[k] + ' ' + p[k].map(x => '«' + esc(pTitle(x)) + '»').join(', '));
    return cap(parts.join('; ') || 'задание');
  }
  const logTail = s => esc(String(s || '').split('\n').slice(-40).join('\n').trimEnd());
  // The card on top of Packages: the running job with its log, or the last
  // job's outcome (a success is shown for 10 minutes, a failure until the
  // next job).
  function jobCard() {
    const j = L.pk && L.pk.job;
    if (!j) return '';
    const ended = j.ended ? new Date(j.ended) : null;
    if (j.state === 'running') {
      const d = j.kind === 'update' ? `${jobWhat(j)} — идёт. Панель перезапустится, страница переподключится сама.` : `${jobWhat(j)} — идёт, это займёт минуты.`;
      return blk('Выполняется сейчас', d, `<div class="bar"><i></i></div><div class="joblog" id="pjlog">${logTail(j.log)}</div>`);
    }
    if (j.state === 'done' && !(ended && Date.now() - ended < 600e3)) return '';
    const st = j.state === 'done' ? pill('выполнено', 'ok') : pill(j.state === 'interrupted' ? 'прервано' : 'ошибка', 'warn');
    return blk('Последнее задание', `${jobWhat(j)}${ended ? ' · ' + ended.toLocaleString(LOC(), { dateStyle: 'short', timeStyle: 'short' }) : ''}`,
      `<p class="note-s">${st} ${j.error ? esc(ru(j.error)) : ''}</p><details class="adv"${j.state === 'done' ? '' : ' open'}><summary>Журнал</summary><div class="joblog" style="margin-top:12px">${logTail(j.log)}</div></details>`);
  }

  // watchJob polls /api/packages/job every 2 s while a package or update
  // job runs and streams its log into the page. Lost polls are
  // expected (the job may restart the panel) and tolerated for about
  // 5 minutes. A finished update reloads the page, since the panel and this
  // script may have changed.
  let watching = false;
  async function watchJob() {
    if (watching) return;
    watching = true;
    const kind = L.pk.job.kind;
    try {
      for (let lost = 0; ; ) {
        await sleep(2000);
        let j;
        try { j = await api('GET', '/api/packages/job'); lost = 0; } catch (e) { if (e.status === 401) return; if (++lost > 150) return; continue; }
        L.pk.job = j;
        const el = $('#pjlog');
        if (j.state === 'running') { if (el && S.route === 'packages') { el.innerHTML = logTail(j.log); el.scrollTop = el.scrollHeight; } continue; }
        if (kind === 'update' && j.state === 'done') { toast('Обновлено — перезагружаю страницу'); await sleep(1200); location.reload(); return; }
        toast(j.state === 'done' ? 'Готово: ' + jobWhat(j).toLowerCase() : 'Задание не выполнено: ' + ru(j.error || ''));
        await loadPackages();
        if (S.route === 'packages') render();
        return;
      }
    } finally { watching = false; }
  }

  // startPlan sends a package plan ({install, remove, upgrade, purge}, catalog
  // keys only) to /api/packages/apply; the helper runs it as a job.
  async function startPlan(plan) {
    closeDlg();
    try {
      const j = await api('POST', '/api/packages/apply', plan);
      if (L.pk) L.pk.job = j;
      toast('Задание поставлено в очередь: смотрите «Выполняется сейчас»');
      await loadPackages();
      render();
    } catch (e) { toast(e.message); }
  }
  L.pkgInstall = k => startPlan({ install: [k] });
  L.pkgUpgrade = k => startPlan({ upgrade: [k] });
  // Removing a package also removes the installed packages that need it.
  const withDeps = k => [k, ...deps(k).filter(d => L.pk.packages.some(p => p.key === d && p.installed))];
  L.pkgRemove = k => startPlan({ remove: withDeps(k), purge: !!($('#pkwipe') && $('#pkwipe').checked) });
  L.pkgAskRemove = k => dialog(`Удалить «${esc(pTitle(k))}»?`, withDeps(k).length > 1 ? `Пакет удаляется с сервера. Вместе с ним удалятся: ${withDeps(k).slice(1).map(d => '«' + esc(pTitle(d)) + '»').join(', ')}.` : 'Пакет удаляется с сервера.',
    `<label class="chk"><input id="pkwipe" type="checkbox"><span>Стереть данные пакета<span class="hint" style="display:block;margin:0">Без галочки данные (настройки, ключи) остаются и вернутся при повторной установке.</span></span></label>`,
    `<button class="btn danger" type="button" onclick="LIVE.pkgRemove('${k}')">Удалить</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>`);
  // Telegram MTProto proxy settings (owner only): port, the TLS domain the
  // proxy pretends to be, the secret and the tg:// link (/api/packages/mtproto).
  L.mtpOpen = async () => {
    try { L.mtp = await api('GET', '/api/packages/mtproto'); } catch (e) { toast(e.message); return; }
    const s = L.mtp || {};
    if (!s.installed) { toast('Прокси Telegram MTProto не установлен'); return; }
    dialog('Прокси Telegram MTProto', 'Клиенты добавляют этот прокси в Telegram: Настройки → Данные и память → Прокси.', `
      <div class="fld"><label for="mtp-host">Сервер</label><input id="mtp-host" class="mono" value="${esc(s.host || '')}" readonly></div>
      <div class="fgrid" style="grid-template-columns:1fr 1fr"><div class="fld"><label for="mtp-port">Порт</label><input id="mtp-port" class="num" value="${s.port || 8448}"></div>
       <div class="fld"><label for="mtp-dom">TLS-домен</label><input id="mtp-dom" class="mono" value="${esc(s.domain || '')}"></div></div>
      <div class="hint">Порт не должен совпадать с 80, 443 и 8443 (веб-сервер и нода). TLS-домен входит в секрет: клиенты Telegram предъявляют его как SNI. Лучше домен этого сервера: тогда имя и адрес совпадают.</div>
      ${!s.domain_match && s.host ? `<div class="note bad" role="status" style="margin:12px 0 0"><span>TLS-домен <b class="mono">${esc(s.domain || '')}</b> не указывает на этот сервер. Фильтр видит, что имя в рукопожатии не совпадает с адресом, и такой прокси часто не работает из российских сетей. Смена домена выпустит новый секрет: ссылку придётся раздать заново.</span><span class="note-acts"><button class="btn sm pri" type="button" onclick="$('#mtp-dom').value='${esc(s.host)}';LIVE.mtpSave(false)">Взять домен ноды</button></span></div>` : ''}
      <div class="dlg-sec">Секрет</div>
      <div class="uri" id="mtp-sec">${esc(s.secret || '')}</div>
      <div class="acts" style="margin:0"><button class="btn sm" type="button" onclick="LIVE.copy('#mtp-sec')">Копировать секрет</button><button class="btn sm" type="button" onclick="LIVE.mtpSave(true)">Новый секрет</button></div>
      <div class="dlg-sec">Ссылка для Telegram</div>
      <div class="uri" id="mtp-link">${esc(s.link || '')}</div>
      <div class="uri" id="mtp-https" hidden>${esc(s.link_https || '')}</div>
      <div class="acts" style="margin:0"><button class="btn sm pri" type="button" onclick="LIVE.copy('#mtp-link')">Копировать ссылку</button>${s.link_https ? `<button class="btn sm" type="button" onclick="LIVE.copy('#mtp-https')">https://t.me/proxy</button>` : ''}</div>`,
      `<button class="btn pri" type="button" onclick="LIVE.mtpSave(false)">Сохранить</button><button class="btn" type="button" onclick="closeDlg()">Закрыть</button>`);
  };
  L.mtpSave = async rotate => {
    const port = +($('#mtp-port') && $('#mtp-port').value || 0), domain = ($('#mtp-dom') && $('#mtp-dom').value || '').trim();
    try {
      L.mtp = await api('POST', '/api/packages/mtproto', { port, domain, rotate_secret: !!rotate });
      toast(rotate ? 'Секрет заменён' : 'Сохранено');
      L.mtpOpen();
    } catch (e) { toast(e.message); }
  };
  // VLESS inbound (owner only): dedicated port, Reality dest, pbk. Member
  // UUIDs are issued on the member card, not here.
  L.vlessOpen = async () => {
    try { L.vl = await api('GET', '/api/packages/vless'); } catch (e) { toast(e.message); return; }
    const s = L.vl || {};
    if (!s.installed) { toast('VLESS не установлен'); return; }
    dialog('Сервер VLESS', 'Клиенты подключаются по ссылке vless://. UUID выдаётся в карточке участника. Ключи Reality общие на пакет.', `
      <div class="fld"><label for="vl-host">Сервер</label><input id="vl-host" class="mono" value="${esc(s.host || '')}" readonly></div>
      <div class="fgrid" style="grid-template-columns:1fr 1fr"><div class="fld"><label for="vl-port">Порт</label><input id="vl-port" class="num" value="${s.port || 4433}"></div>
       <div class="fld"><label for="vl-dest">Цель Reality (dest)</label><input id="vl-dest" class="mono" value="${esc(s.dest || '')}"></div></div>
      <div class="hint">Порт не должен совпадать с 80, 443, 8091 и 8443 (веб-сервер, нода, панель). SNI берётся из dest. Клиент стучится на имя ноды.</div>
      <div class="dlg-sec">Публичный ключ</div>
      <div class="uri" id="vl-pbk">${esc(s.public_key || '')}</div>
      <div class="uri" id="vl-sid" hidden>${esc(s.short_id || '')}</div>
      <div class="acts" style="margin:0"><button class="btn sm" type="button" onclick="LIVE.copy('#vl-pbk')">Копировать ключ</button><button class="btn sm" type="button" onclick="LIVE.vlessSave(true)">Новые ключи Reality</button></div>`,
      `<button class="btn pri" type="button" onclick="LIVE.vlessSave(false)">Сохранить</button><button class="btn" type="button" onclick="closeDlg()">Закрыть</button>`);
  };
  L.vlessSave = async rotate => {
    const port = +($('#vl-port') && $('#vl-port').value || 0), dest = ($('#vl-dest') && $('#vl-dest').value || '').trim();
    try {
      L.vl = await api('POST', '/api/packages/vless', { port, dest, rotate_keys: !!rotate });
      toast(rotate ? 'Ключи заменены' : 'Сохранено');
      L.vlessOpen();
    } catch (e) { toast(e.message); }
  };
  // Switch a package's service on or off without removing it.
  L.pkgUnit = async (k, on) => {
    try {
      const p = await api('POST', '/api/packages/unit', { key: k, on });
      const i = L.pk.packages.findIndex(x => x.key === k);
      if (i >= 0) L.pk.packages[i] = p;
      toast(on ? `«${pTitle(k)}» включён` : `«${pTitle(k)}» выключен`);
    } catch (e) { toast(e.message); }
    render();
  };

  function pkState(p) {
    if (p.busy) return pill({ install: 'устанавливается…', remove: 'удаляется…', upgrade: 'обновляется…' }[p.busy], 'busy');
    if (!p.installed) return '<span class="mute">не установлен</span>';
    if (!p.service) return pill('установлен', 'ok');
    if (p.active === 'active') return pill('работает', 'ok');
    if (p.active === 'failed') return pill('сбой', 'warn');
    if (!p.enabled) return pill('выключен');
    return pill(esc(p.active || 'нет данных'));
  }
  // One package row with the buttons the role may use. Nothing can be changed
  // while a job runs. Base packages (node, nginx) cannot be removed.
  function pkRow(p) {
    const can = L.can('packages') && !jobRunning() && !p.busy;
    let a = '';
    if (p.key === 'node' || (p.key === 'mail' && p.installed)) a += `<button class="icb" type="button" aria-label="Настройки" onclick="go('${p.key === 'mail' ? 'mail' : 'node'}')">${ic('i-gear')}</button>`;
    if (p.key === 'mtproto' && p.installed && owner()) a += `<button class="icb" type="button" aria-label="Настройки" onclick="LIVE.mtpOpen()">${ic('i-gear')}</button>`;
    if (p.key === 'vless' && p.installed && owner()) a += `<button class="icb" type="button" aria-label="Настройки" onclick="LIVE.vlessOpen()">${ic('i-gear')}</button>`;
    const parent = PREQ[p.key] && L.pk.packages.find(x => x.key === PREQ[p.key]);
    if (can && p.installed && p.candidate) a += `<button class="btn sm" type="button" onclick="LIVE.pkgUpgrade('${p.key}')">Обновить до ${esc(upstream(p.candidate) === upstream(p.version) ? p.candidate.replace(/^\d+:/, '') : upstream(p.candidate))}</button>`;
    if (can && !p.installed && (!parent || parent.installed)) a += `<button class="btn sm pri" type="button" onclick="LIVE.pkgInstall('${p.key}')">Установить</button>`;
    if (can && !p.installed && parent && !parent.installed) a += `<span class="mute" style="font-size:13px">нужен «${esc(pTitle(parent.key))}»</span>`;
    if (can && p.installed && p.service && !p.base) a += p.active === 'active' || p.enabled
      ? `<button class="btn sm" type="button" onclick="LIVE.pkgUnit('${p.key}',false)">Выключить</button>`
      : `<button class="btn sm" type="button" onclick="LIVE.pkgUnit('${p.key}',true)">Включить</button>`;
    a += can && p.installed && !p.base ? `<button class="icb del" type="button" aria-label="Удалить" onclick="LIVE.pkgAskRemove('${p.key}')">${ic('i-trash')}</button>` : `<span class="icb" aria-hidden="true" style="visibility:hidden"></span>`;
    const disk = p.disk_mb ? (p.installed ? '' : '≈ ') + p.disk_mb + ' MB' : '—';
    return `<tr><td><b>${esc(pTitle(p.key))}</b><span class="sub">${esc(pNote(p.key))}</span></td><td>${pkState(p)}</td><td class="mono mute">${p.installed && p.version ? esc(upstream(p.version)) : '—'}</td><td class="mono mute">${esc(p.ports || '—')}<br>${disk}</td><td class="r"><div class="cell-acts">${a}</div></td></tr>`;
  }

  // Update from GitHub Releases: mode, channel and install window as the
  // server stores them (/api/update/*), with their Russian labels.
  const UM = [['auto', 'Устанавливать автоматически'], ['notify', 'Проверять и сообщать'], ['off', 'Не проверять']];
  const UC = [['stable', 'Только стабильные'], ['pre', 'Включая pre-release']];
  const UW = [['daily', 'Ежедневно 04:00–05:00'], ['sunday', 'По воскресеньям 04:00–05:00'], ['now', 'Сразу после выхода']];
  const opts = (l, v) => l.map(([k, t]) => `<option value="${k}" ${k === v ? 'selected' : ''}>${t}</option>`).join('');
  const when = v => v ? new Date(v).toLocaleString(LOC(), { dateStyle: 'short', timeStyle: 'short' }) : '—';
  function updBlock() {
    const u = L.upd;
    if (!u) return '';
    const state = u.error ? `<span style="color:var(--bad)">${esc(ru(u.error))}</span>` : !u.checked ? 'не проверялось' : u.available ? `доступна ${esc(u.latest.replace(/^v/, ''))}` : 'актуально';
    const dis = L.can('packages') ? '' : 'disabled';
    return blk('Обновление из релизов', 'github.com/a3app/loft · Releases. Нода и панель обновляются вместе; архив сверяется с SHA256SUMS, при сбое возвращается прежняя версия.',
      `<div class="card"><dl class="kv" style="margin-bottom:16px"><div><dt>Установлено</dt><dd class="mono">${esc(u.version)}</dd></div><div><dt>Последний релиз</dt><dd class="mono">${u.latest ? esc(u.latest.replace(/^v/, '')) + (u.latest_date ? ' · ' + new Date(u.latest_date).toLocaleDateString(LOC()) : '') : '—'}</dd></div><div><dt>Состояние</dt><dd>${state}</dd></div><div><dt>Последняя проверка</dt><dd>${when(u.checked)}</dd></div></dl>
       ${L.can('packages') ? `<div class="acts"><button class="btn" type="button" onclick="LIVE.updCheck(this)">Проверить сейчас</button>${u.available && !jobRunning() ? `<button class="btn pri" type="button" onclick="LIVE.updApply()">Обновить до ${esc(u.latest.replace(/^v/, ''))}</button>` : ''}</div>` : ''}
       <div style="display:grid;grid-template-columns:repeat(auto-fill,minmax(min(260px,100%),1fr));gap:20px">
        <div class="fld"><label for="um">Режим</label><select id="um" ${dis} onchange="LIVE.updSave()">${opts(UM, u.mode)}</select></div>
        <div class="fld"><label for="uc">Канал</label><select id="uc" ${dis} onchange="LIVE.updSave()">${opts(UC, u.channel)}</select></div>
        <div class="fld"><label for="uw">Окно установки</label><select id="uw" ${dis} onchange="LIVE.updSave()">${opts(UW, u.window)}</select></div>
       </div></div>`);
  }
  L.updCheck = async b => {
    b.disabled = true;
    try { L.upd = await api('POST', '/api/update/check', {}); toast(L.upd.error ? ru(L.upd.error) : L.upd.available ? 'Есть новая версия' : 'Стоит последняя версия'); } catch (e) { toast(e.message); }
    render();
  };
  L.updSave = async () => {
    try { L.upd = await api('POST', '/api/update/settings', { mode: $('#um').value, channel: $('#uc').value, window: $('#uw').value }); toast('Сохранено'); } catch (e) { toast(e.message); }
    render();
  };
  L.updApply = () => dialog(`Обновить до ${esc(L.upd.latest.replace(/^v/, ''))}?`, 'Нода и панель перезапустятся: подключения прервутся на несколько секунд, страница переподключится сама. Если новая версия не поднимется, вернётся прежняя.', '',
    `<button class="btn pri" type="button" onclick="LIVE.updGo()">Обновить</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>`);
  L.updGo = async () => {
    closeDlg();
    try { const j = await api('POST', '/api/update/apply', { tag: L.upd.latest }); L.pk = L.pk || { packages: [] }; L.pk.job = j; render(); watchJob(); } catch (e) { toast(e.message); }
  };

  function packagesView() {
    if (!L.pk || readErrors.has('packages')) return pendingPage('packages', 'Пакеты', loadPackages);
    const l = Array.isArray(L.pk.packages) ? L.pk.packages : [], n = l.filter(p => !p.base);
    let grp = '', rows = '';
    for (const p of l) {
      if (p.group !== grp) { grp = p.group; rows += `<tr class="grp"><td colspan="5">${esc(PG[grp] || grp)}</td></tr>`; }
      rows += pkRow(p);
    }
    return pageHead('Пакеты', 'Ставится только то, что вы выбрали. Удаление сохраняет данные, пока вы не отметите «стереть».') + jobCard() + updBlock() +
      blk('Пакеты сервера', `${n.filter(p => p.installed).length} из ${n.length} установлено`,
        (L.can('packages') ? `<div class="acts"><button class="btn pri" type="button" ${jobRunning() ? 'disabled' : ''} onclick="openPicker()">Выбрать пакеты</button></div>` : '') +
        table(['Пакет', 'Состояние', 'Версия', 'Порты / диск', { t: '', r: 1 }], rows));
  }

  /* the picker, as in the mock: check what must be on the server */
  // P.pick is the set of keys that should end up installed (null: start from
  // what is installed now), P.q the search text, P.wipe the "erase data" box.
  // The difference with the installed set becomes one install/remove plan.
  const P = { pick: null, q: '', wipe: false };
  function picker() {
    const l = Array.isArray(L.pk.packages) ? L.pk.packages : [];
    if (!P.pick) P.pick = new Set(l.filter(p => !p.base && p.installed).map(p => p.key));
    const q = P.q.trim().toLowerCase();
    const add = l.filter(p => !p.base && !p.installed && P.pick.has(p.key)), del = l.filter(p => !p.base && p.installed && !P.pick.has(p.key));
    const mb = add.reduce((s, p) => s + (p.disk_mb || 0), 0);
    let grp = '', rows = '';
    for (const p of l) {
      const t = pTitle(p.key), d = pNote(p.key);
      if (PREQ[p.key] && !P.pick.has(PREQ[p.key])) continue;
      if (q && !(t + ' ' + d).toLowerCase().includes(q)) continue;
      if (p.group !== grp) { grp = p.group; rows += `<div class="pp-g">${esc(PG[grp] || grp)}</div>`; }
      const on = p.base || P.pick.has(p.key), chg = !p.base && on !== p.installed;
      const st = p.base ? 'основа' : p.installed ? 'установлен' : 'не установлен';
      rows += `<label class="pp ${PREQ[p.key] ? 'sub' : ''} ${chg ? 'chg' : ''}"><span class="pp-t"><b>${esc(t)}</b><span class="hint" style="margin:2px 0 0">${esc(d)}</span></span>
        <span class="pp-s">${chg ? (on ? 'поставить' : 'удалить') : st}</span><input type="checkbox" ${on ? 'checked' : ''} ${p.base ? 'disabled' : ''} aria-label="${esc(t)}" onchange="LIVE.pick('${p.key}',this.checked)"></label>`;
    }
    const all = l.filter(p => !p.base).map(p => p.key);
    dialog('Выбрать пакеты', 'Отметьте, что должно стоять на сервере. Основа не удаляется.', `
      <div class="pp-sets"><button type="button" class="btn sm" onclick="LIVE.pickSet(${esc(JSON.stringify(all))})">Всё</button><button type="button" class="btn sm ghost" onclick="LIVE.pickSet(null)">Как сейчас</button></div>
      <div class="fld"><label for="pq">Поиск</label><input id="pq" value="${esc(P.q)}" placeholder="wireguard, zerotier…" oninput="LIVE.pickQ(this.value)"></div>
      <div class="pp-list">${rows || '<p class="mute">Ничего не нашлось.</p>'}</div>
      ${del.length ? `<label class="chk"><input type="checkbox" ${P.wipe ? 'checked' : ''} onchange="LIVE.P.wipe=this.checked"><span>Стереть данные удаляемых пакетов<span class="hint" style="display:block;margin:0">Без галочки данные (настройки, ключи) остаются и вернутся при повторной установке.</span></span></label>` : ''}`,
      `<span class="pp-sum">${add.length || del.length ? `${add.length ? `поставить ${add.length} · ≈ ${mb} МБ` : ''}${add.length && del.length ? ' · ' : ''}${del.length ? `удалить ${del.length}` : ''}` : 'Изменений нет'}</span>
       <button class="btn pri" type="button" ${add.length || del.length ? '' : 'disabled'} onclick="LIVE.pickApply()">Применить</button><button class="btn" type="button" onclick="LIVE.P.pick=null;closeDlg()">Отмена</button>`);
  }
  L.P = P;
  L.pick = (k, on) => { if (on) P.pick.add(k); else { P.pick.delete(k); deps(k).forEach(d => P.pick.delete(d)); } picker(); };
  L.pickSet = l => { P.pick = l ? new Set(l) : null; if (!l) P.q = ''; picker(); };
  // Redraw 200 ms after typing stops, then put the cursor back into the field.
  L.pickQ = v => { P.q = v; clearTimeout(L._pq); L._pq = setTimeout(() => { if (!$('#pq')) return; picker(); const e = $('#pq'); e.focus(); e.setSelectionRange(e.value.length, e.value.length); }, 200); };
  L.pickApply = () => {
    const l = L.pk.packages;
    const plan = { install: l.filter(p => !p.base && !p.installed && P.pick.has(p.key)).map(p => p.key), remove: l.filter(p => !p.base && p.installed && !P.pick.has(p.key)).map(p => p.key), purge: P.wipe };
    P.pick = null; P.wipe = false;
    startPlan(plan);
  };

  /* ── settings: the mock's blocks with the server's values ── */
  // Panel settings (/api/settings), the server's time zone and the list of
  // zones it knows (/api/settings/timezone). Each block saves on its own.
  L.st = null; L.tz = null;
  const IDLE = [['30m', 'через 30 минут'], ['8h', 'через 8 часов'], ['off', 'не выходить']];
  const SMAX = [['7d', '7 дней'], ['30d', '30 дней']];
  const LANGS = [['en', 'English'], ['ru', 'Русский'], ['zh', '中文']];
  const SEC = [['starttls', 'STARTTLS'], ['tls', 'SSL/TLS'], ['none', 'Без шифрования']];
  const EV = [['cert', 'Скоро истечёт сертификат'], ['update', 'Установлено обновление или откат'], ['node', 'Нода loft не запустилась'], ['backup', 'Резервная копия по расписанию не удалась']];
  function loadSettings() { return readPage('settings', readSettings); }
  async function readSettings() {
    const [st, tz] = await Promise.allSettled([api('GET', '/api/settings'), api('GET', '/api/settings/timezone')]);
    if (st.status === 'fulfilled') { L.st = st.value; L.portActivity = !!L.st.port_activity; } else throw new Error('Настройки не прочитаны: ' + st.reason.message);
    L.tz = tz.status === 'fulfilled' && Array.isArray(tz.value?.zones) && tz.value.zones.length ? tz.value : null;
  }
  function qrButton(svg) {
    if (!svg) return '';
    // Integer module widths keep small codes sharp on standard and Retina screens.
    const modules = Number(svg.match(/viewBox="0 0 (\d+) /)?.[1]);
    const dpr = window.devicePixelRatio || 1;
    const side = modules * Math.max(2, Math.floor(218 * dpr / modules)) / dpr;
    return `<button type="button" class="qr qr-zoom" style="--qr-size:${side}px" title="Увеличить QR-код" aria-label="Увеличить QR-код" onclick="LIVE.enlargeQR(this)">${svg}</button>`;
  }
  function fitLargeQR(dlg) {
    const svg = dlg.querySelector('svg');
    const dpr = window.devicePixelRatio || 1;
    const limit = Math.max(1, Math.min(innerWidth - 32, innerHeight - 32, 420));
    const modules = svg.viewBox.baseVal.width;
    // At large scales prefer an odd pitch so each module center falls on a
    // pixel center. Keep all available pixels when modules are small.
    let pitch = Math.floor(Math.min(8, limit / modules) * dpr);
    if (pitch >= 8 && pitch % 2 === 0) pitch--;
    const side = pitch ? modules * pitch / dpr : limit;
    svg.style.width = side + 'px';
    // Native dialog centering can shift the entire grid by half a pixel.
    const center = span => Math.round((span - side) * dpr / 2) / dpr + 'px';
    dlg.style.left = center(innerWidth);
    dlg.style.top = center(innerHeight);
  }
  window.addEventListener('resize', () => {
    const dlg = $('.qr-large[open]');
    if (dlg) fitLargeQR(dlg);
  });
  L.enlargeQR = button => {
    const dlg = document.createElement('dialog');
    dlg.className = 'qr-large';
    dlg.innerHTML = `<button type="button" aria-label="Закрыть"></button>`;
    const svg = button.querySelector('svg').cloneNode(true);
    dlg.firstChild.append(svg);
    fitLargeQR(dlg);
    dlg.onkeydown = e => { if (e.key === 'Escape') e.stopPropagation(); };
    dlg.onclick = () => dlg.close();
    dlg.onclose = () => dlg.remove();
    button.parentElement.append(dlg);
    if (window.I18N) I18N.apply(dlg);
    dlg.showModal();
  };

  const QR_STYLES = [['loft', 'Loft'], ['brass', 'Loft · Латунь'], ['custom', 'Свой логотип'], ['none', 'Без логотипа']];
  function logoSettings(st) {
    const edit = L.can('settings'), saved = st.qr_logo || 'loft';
    return blk('QR-коды Loft', 'Пример с тестовой ссылкой. Нажмите на код, чтобы увеличить.', `
      <div class="qr-settings">
        <div id="qrSample">${qrButton(st.qr_preview)}</div>
        <div class="qr-controls">
          <div class="fld"><label for="stQRLogo">Логотип в центре</label>
            <select id="stQRLogo" onchange="LIVE.qrChoose()" ${edit ? '' : 'disabled'}>${opts(QR_STYLES, saved)}</select>
          </div>
          <div id="qrUpload" ${edit && saved === 'custom' ? '' : 'hidden'}>
            <input id="qrFile" type="file" hidden accept="image/png,image/webp,image/svg+xml" onchange="LIVE.qrChoose()">
            <button class="btn sm" type="button" onclick="document.getElementById('qrFile').click()">Выбрать файл</button>
            <div class="hint">PNG, WebP или SVG с прозрачным фоном, до 2 МБ. Отступ повторяет форму знака.</div>
          </div>
          <div id="qrError" class="bad" role="alert" hidden></div>
          ${edit ? '<button type="button" class="btn pri sm" id="qrSave" disabled onclick="LIVE.qrSave()">Сохранить</button>' : ''}
        </div>
      </div>`);
  }
  // Rasterize locally as an image. No untrusted markup or file names enter the DOM.
  async function logoPNG(file) {
    if (!['image/png','image/webp','image/svg+xml'].includes(file.type) || file.size > 2 * 1024 * 1024)
      throw new Error('Выберите PNG, WebP или SVG до 2 МБ.');
    const img = new Image();
    img.src = await new Promise((resolve, reject) => {
      const reader = new FileReader();
      reader.onload = () => resolve(reader.result);
      reader.onerror = () => reject(new Error('Не удалось прочитать логотип.'));
      reader.readAsDataURL(file);
    });
    try { await img.decode(); } catch { throw new Error('Не удалось прочитать логотип.'); }
    const scale = 192 / Math.max(img.naturalWidth, img.naturalHeight);
    const canvas = document.createElement('canvas');
    canvas.width = Math.max(1, Math.round(img.naturalWidth * scale));
    canvas.height = Math.max(1, Math.round(img.naturalHeight * scale));
    canvas.getContext('2d').drawImage(img, 0, 0, canvas.width, canvas.height);
    return canvas.toDataURL('image/png').split(',')[1];
  }
  L.qrChoose = async () => {
    const select = $('#stQRLogo'), save = $('#qrSave'), box = $('#qrSample'), error = $('#qrError');
    const logo = select.value, custom = logo === 'custom', file = $('#qrFile').files[0];
    $('#qrUpload').hidden = !custom;
    const ticket = select.ticket = {};
    save.disabled = true;
    error.hidden = true;
    const show = svg => { box.innerHTML = qrButton(svg); if (window.I18N) I18N.apply(box); };
    if (logo === L.st.qr_logo && (!custom || !file)) { show(L.st.qr_preview); return; }
    if (custom && !file) {
      box.innerHTML = `<button type="button" class="qr-pick" onclick="document.getElementById('qrFile').click()">Выбрать файл</button>`;
      if (window.I18N) I18N.apply(box);
      return;
    }
    try {
      const req = { logo, png: custom ? await logoPNG(file) : '' };
      const preview = await api('POST', '/api/settings/qr', { ...req, preview: true });
      if (!select.isConnected || select.ticket !== ticket) return;
      show(preview.qr_preview);
      select.pendingQR = req;
      save.disabled = false;
    } catch (e) {
      if (select.ticket !== ticket) return;
      error.textContent = e.message; error.hidden = false;
      if (window.I18N) I18N.apply(error);
    }
  };
  L.qrSave = once(async () => {
    const select = $('#stQRLogo'), save = $('#qrSave'), file = $('#qrFile');
    if (save.disabled || !select.pendingQR) return;
    select.disabled = file.disabled = save.disabled = true;
    try {
      const result = await api('POST', '/api/settings/qr', select.pendingQR);
      if (L.st) Object.assign(L.st, result);
      select.pendingQR = null;
      file.value = '';
      toast('Сохранено');
    } catch (e) { save.disabled = false; toast(e.message); }
    finally { select.disabled = file.disabled = false; }
  });


  function settingsView() {
    if (!L.can('settings', 1)) return pageHead('Настройки', '') + `<div class="empty"><div class="empty-ic">${ic('i-gear', 28)}</div><b>Нет доступа</b><p>Вашей роли этот раздел не виден.</p></div>`;
    if (!L.st || readErrors.has('settings')) return pendingPage('settings', 'Настройки', loadSettings);
    const st = L.st, n = st.notify, tz = L.tz;
    const zones = tz ? tz.zones.map(z => `<option ${z === tz.zone ? 'selected' : ''}>${esc(z)}</option>`).join('') : '<option>—</option>';
    return pageHead('Настройки', 'Настройки самой панели: адрес, язык, часовой пояс, вход, уведомления.') +
      blk('Мастер установки', 'Пройти шаги первой настройки заново: домен, сертификат, первый участник сети, пакеты. Уже сделанное не стирается.', `<button class="btn" type="button" onclick="S.wz.step=2;go('setup')">Открыть мастер</button>`) +
      blk('Панель', '', grid(`<div><div class="fld"><label for="st1">Адрес панели</label><input id="st1" class="mono" value="${esc(st.panel || location.hostname)}" readonly></div><div class="hint">Имена и сертификаты меняются в мастере установки — шаги «Домен и DNS» и «Сертификат».</div></div>
        <div><div class="fld"><label for="st2">Язык по умолчанию</label><select id="st2" onchange="LIVE.stPanel()">${opts(LANGS, st.lang)}</select></div><div class="hint">Для страницы входа и тех, кто не выбрал язык сам.</div></div>
        <div><div class="fld"><label for="st3">Часовой пояс сервера</label><select id="st3" ${tz ? '' : 'disabled'} onchange="LIVE.stTz(this)">${zones}</select></div><div class="hint">По нему считается окно установки обновлений.</div></div>`)+
      `<label class="sw" style="margin-top:16px"><input id="stPortAct" type="checkbox" ${st.port_activity ? 'checked' : ''} aria-label="Линк и активность на портах" onchange="LIVE.stPanel()"><i></i><span>Линк и активность на портах</span></label>
      <div class="hint">Как на классическом свитче: слева линк, справа мигает при трафике. Выкл — один огонёк «в сети».</div>`) +
      logoSettings(st) +
      blk('Файлы .loft', 'Какие части входят в имя исходящего в профиле участника. Ссылка loft:// не меняется.', loftOutboundBlock(st)) +
      blk('Вход', 'Блокировка адресов после неудачных входов — в <a href="#system">Системе</a>.', grid(`<div class="fld"><label for="st4">Выходить при бездействии</label><select id="st4" onchange="LIVE.stPanel()">${opts(IDLE, st.session_idle)}</select></div>
        <div class="fld"><label for="st5">Срок сессии</label><select id="st5" onchange="LIVE.stPanel()">${opts(SMAX, st.session_max)}</select></div>`)) +
      blk('Уведомления', 'Письма о событиях уходят через SMTP-сервер, указанный здесь.', `<div class="card">${grid(`<div class="fld"><label for="st6">Кому</label><input id="st6" type="email" value="${esc(n.to)}" placeholder="admin@example.net"></div>
        <div class="fld"><label for="st7">Отправитель</label><input id="st7" type="email" value="${esc(n.from)}" placeholder="panel@example.net"></div>
        <div class="fld"><label for="st8">SMTP-сервер</label><input id="st8" class="mono" value="${esc(n.host)}" placeholder="smtp.example.net"></div>
        <div class="fld"><label for="st9">Порт</label><input id="st9" class="mono" inputmode="numeric" value="${esc(n.port || 587)}"></div>
        <div class="fld"><label for="st10">Шифрование</label><select id="st10">${opts(SEC, n.security)}</select></div>
        <div class="fld"><label for="st11">Логин</label><input id="st11" value="${esc(n.user)}" autocomplete="off"></div>
        <div><div class="fld"><label for="st12">Пароль</label><input id="st12" type="password" autocomplete="new-password" placeholder="${n.has_password ? 'сохранён' : ''}" data-pw-optional></div><div class="hint">${n.has_password ? 'Пусто — оставить сохранённый.' : 'Если SMTP-сервер требует вход.'}</div></div>`)}
        <div style="display:flex;flex-direction:column;gap:4px;margin-top:16px">${EV.map(([k, t]) => `<label class="chk"><input type="checkbox" data-ev="${k}" ${n.events.includes(k) ? 'checked' : ''}>${t}</label>`).join('')}</div>
        <div class="acts" style="margin:16px 0 0"><button class="btn pri sm" type="button" onclick="LIVE.stNotify(this)">Сохранить</button><button class="btn sm" type="button" ${n.host && n.to ? '' : 'disabled'} onclick="LIVE.stTest(this)">Отправить пробное</button></div></div>`);
  }
  // The outbound name in a member's .loft profile, joined from the parts the
  // owner ticked: host, member id, front (e.g. "vpn.example.net-bob-get").
  // With nothing ticked the front alone is used. Only a preview here; the
  // server builds the real file.
  function loftObName(o, host, member, front) {
    const h = !!o.host, m = !!o.member, f = !!o.front || (!o.host && !o.member);
    const p = [];
    if (h && host) p.push(host);
    if (m && member) p.push(member);
    if (f && front) p.push(front);
    return p.join('-') || front;
  }
  function loftOutboundBlock(st) {
    const o = st.loft_outbound || { member: true, front: true };
    const host = (L.node && L.node.host) || st.node || location.hostname;
    const member = (NETS[0] && NETS[0].members[0] && NETS[0].members[0].id) || 'bob';
    const name = loftObName(o, host, member, 'get');
    return `<div class="chk-row">
      <label class="chk"><input id="stLoftHost" type="checkbox" ${o.host ? 'checked' : ''} onchange="LIVE.stLoft()"><span>Хост</span></label>
      <label class="chk"><input id="stLoftMember" type="checkbox" ${o.member ? 'checked' : ''} onchange="LIVE.stLoft()"><span>Участник</span></label>
      <label class="chk"><input id="stLoftFront" type="checkbox" ${o.front ? 'checked' : ''} onchange="LIVE.stLoft()"><span>Фронт</span></label>
    </div>
    <pre class="mono" id="stLoftPrev" style="margin:12px 0 0">outbounds:\n  - name: ${esc(name)}</pre>
    <div class="hint">Меняется в новых файлах и при повторном скачивании, если ключи хранятся в панели.</div>`;
  }
  L.stLoft = () => {
    const o = { host: $('#stLoftHost').checked, member: $('#stLoftMember').checked, front: $('#stLoftFront').checked };
    if (!o.host && !o.member && !o.front) { $('#stLoftFront').checked = true; o.front = true; }
    if (L.st) L.st.loft_outbound = o;
    const prev = $('#stLoftPrev');
    if (prev) {
      const host = (L.node && L.node.host) || (L.st && L.st.node) || location.hostname;
      const member = (NETS[0] && NETS[0].members[0] && NETS[0].members[0].id) || 'bob';
      prev.textContent = 'outbounds:\n  - name: ' + loftObName(o, host, member, 'get');
    }
    L.stPanel();
  };
  // Saves the "panel" block: idle sign-out, session length, default language
  // and the .loft outbound name parts (/api/settings/panel).
  L.stPanel = async () => {
    try {
      const loft = $('#stLoftHost') ? {
        host: $('#stLoftHost').checked, member: $('#stLoftMember').checked, front: $('#stLoftFront').checked
      } : undefined;
      if (loft && !loft.host && !loft.member && !loft.front) loft.front = true;
      const act = $('#stPortAct') ? $('#stPortAct').checked : !!(L.st && L.st.port_activity);
      L.st = await api('POST', '/api/settings/panel', { session_idle: $('#st4').value, session_max: $('#st5').value, lang: $('#st2').value, loft_outbound: loft, port_activity: act });
      L.portActivity = !!(L.st && L.st.port_activity);
      if (window.I18N) I18N.def(L.st.lang);
      toast('Сохранено');
    } catch (e) { toast(e.message); }
    render();
  };
  L.stTz = async sel => {
    sel.disabled = true;
    try { L.tz = await api('POST', '/api/settings/timezone', { zone: sel.value }); toast('Часовой пояс сервера: ' + L.tz.zone); } catch (e) { toast(e.message); }
    render();
  };
  // E-mail notifications: recipient, SMTP server and which events to send.
  // An empty password field keeps the stored one.
  L.stNotify = async b => {
    const port = parseInt($('#st9').value, 10) || 0;
    const body = { to: $('#st6').value.trim(), from: $('#st7').value.trim(), host: $('#st8').value.trim(), port, security: $('#st10').value,
      user: $('#st11').value.trim(), password: $('#st12').value, events: [...document.querySelectorAll('[data-ev]')].filter(i => i.checked).map(i => i.dataset.ev) };
    b.disabled = true;
    try { L.st = await api('POST', '/api/settings/notify', body); toast('Сохранено'); render(); } catch (e) { toast(e.message); b.disabled = false; }
  };
  L.stTest = async b => {
    b.disabled = true;
    try { await api('POST', '/api/settings/notify/test', {}); toast('Пробное письмо отправлено'); } catch (e) { toast(e.message); }
    b.disabled = false;
  };

  /* ── Network and IP: addresses and routes ── */
  // /api/net lists the server's IP addresses (with who listens on each),
  // routes and network devices. An address or route change is applied at
  // once but held: L.net.pending holds it with a deadline, and unless the
  // user confirms within 2 minutes the server undoes it by itself. This keeps
  // a wrong change from cutting the server off for good.
  L.net = null;
  // Process names from the listening sockets, shown by friendlier names.
  const PROC = { 'loft-node': 'нода loft', nginx: 'nginx', 'loft-panel': 'панель', master: 'postfix', 'zerotier-one': 'zerotier' };
  // listenText turns ["loft-node :443/tcp", "nginx :80/tcp", ...] into one
  // "name :443 · name :80" line, one entry per process (names from PROC).
  function listenText(l) {
    const by = {};
    for (const x of l || []) {
      const m = x.match(/^(\S+) :(\d+)\/(\w+)$/);
      if (!m || m[1] === '?') continue; // a socket of another namespace: no process to name
      const n = PROC[m[1]] || m[1], p = ':' + m[2] + (m[3] === 'udp' ? ' udp' : '');
      (by[n] = by[n] || []).includes(p) || by[n].push(p);
    }
    const t = Object.entries(by).map(([n, ps]) => `${esc(n)} ${ps.join(', ')}`).join(' · ');
    return t || '<span class="mute">свободен</span>';
  }
  async function loadNet() {
    try { L.net = await api('GET', '/api/net'); } catch (e) { toast('Адреса не прочитаны: ' + e.message); L.net = L.net || { addrs: [], routes: [], devs: [] }; }
    pendTick();
  }
  // pendTick counts down the held change on the page; when time is up it
  // reloads /api/net (3 s later, to give the server time to undo it).
  let pendTimer = 0;
  function pendTick() {
    clearInterval(pendTimer);
    const p = L.net && L.net.pending;
    if (!p) return;
    pendTimer = setInterval(() => {
      const el = $('#npLeft'), left = Math.max(0, Math.round((new Date(p.deadline) - Date.now()) / 1000));
      if (el) el.textContent = Math.floor(left / 60) + ':' + String(left % 60).padStart(2, '0');
      if (left === 0) { clearInterval(pendTimer); setTimeout(() => loadNet().then(() => { if (S.route === 'adapters' || S.route === 'addrs' || S.route === 'network') render(); }), 3000); }
    }, 1000);
  }
  const chgText = c => ({ 'add-addr': `добавлен адрес ${c.addr}`, 'del-addr': `убран адрес ${c.addr}`, 'add-route': `добавлен маршрут ${c.dst}`, 'del-route': `убран маршрут ${c.dst}` }[c.op] || c.op);
  // The addresses and routes blocks. Only entries the panel added can be
  // deleted here; nothing can be changed while another change is held.
  function netAddrLive() {
    const n = L.net, p = n.pending, own = L.can('network');
    const bar = p ? `<div class="note" role="status"><span><b>Применено: ${esc(chgText(p.change))}.</b> <span class="mute">Подтвердите, иначе через <b id="npLeft">2:00</b> изменение откатится само.</span></span>
      ${own ? `<span class="note-acts"><button class="btn sm ghost" type="button" onclick="LIVE.netHeld('revert')">Откатить сейчас</button><button class="btn sm pri" type="button" onclick="LIVE.netHeld('confirm')">Подтвердить</button></span>` : ''}</div>` : '';
    const del = (fn) => own && !p ? `<button class="icb del" type="button" aria-label="Удалить" onclick="event.stopPropagation();${fn}">${ic('i-trash')}</button>` : '';
    return bar + blk('Адреса сервера', 'Изменение адреса или маршрута откатывается само через 2 минуты, если его не подтвердить.',
      (own ? `<div class="acts"><button class="btn" type="button" ${p ? 'disabled' : ''} onclick="LIVE.openAddr()">${ic('i-plus')}Добавить IP</button></div>` : '') +
      table(['Адрес', 'Интерфейс', 'Шлюз', 'Кто слушает', 'PTR', { t: '', r: 1 }], n.addrs.map(a => `<tr><td class="mono">${esc(a.addr)}${a.primary ? ' <span class="mute">основной</span>' : ''}${a.panel ? ' <span class="mute">добавлен в панели</span>' : ''}</td><td class="mono">${esc(a.dev)}</td><td class="mono">${esc(a.gateway || '—')}</td><td>${listenText(a.listen)}</td><td class="mono mute">${esc(a.ptr || '—')}</td>
        <td class="r"><div class="cell-acts">${a.panel ? del(`LIVE.netDel('addr','${esc(a.addr)}','${esc(a.dev)}')`) : ''}</div></td></tr>`).join(''))) +
      blk('Маршруты', '', (own ? `<div class="acts"><button class="btn" type="button" ${p ? 'disabled' : ''} onclick="LIVE.openRoute()">${ic('i-plus')}Добавить маршрут</button></div>` : '') +
        table(['Назначение', 'Через', 'Интерфейс', 'Источник', { t: '', r: 1 }], n.routes.map(r => `<tr><td class="mono">${esc(r.dst)}</td><td class="mono">${esc(r.via || '—')}</td><td class="mono">${esc(r.dev)}</td><td class="mute">${{ system: 'система', panel: 'панель', channel: 'канал' }[r.source] || esc(r.source)}</td>
          <td class="r"><div class="cell-acts">${r.source === 'panel' ? del(`LIVE.netDel('route','${esc(r.dst)}','${esc(r.dev)}','${esc(r.via || '')}')`) : ''}</div></td></tr>`).join(''))) +
      `<p class="blk-d">Сети loft и их VLAN с диапазонами адресов — в разделе <a href="#segments">Сегменты сети</a>.</p>`;
  }
  const devOpts = () => (L.net.devs || []).map(d => `<option>${esc(d)}</option>`).join('');
  L.openAddr = () => dialog('Добавить IP', 'Адрес появится на сервере сразу. Если не подтвердить, через 2 минуты он уберётся сам.',
    `<div><div class="fld"><label for="na1">Адрес с префиксом</label><input id="na1" class="mono" placeholder="203.0.113.11/32"></div><div class="hint">Адрес, выданный хостером для этого сервера.</div></div>
     <div class="fld"><label for="na2">Интерфейс</label><select id="na2">${devOpts()}</select></div>`,
    `<button class="btn pri" type="button" onclick="LIVE.netAdd('add-addr')">Добавить</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>`);
  L.openRoute = () => dialog('Добавить маршрут', 'Маршрут появится на сервере сразу. Если не подтвердить, через 2 минуты он уберётся сам.',
    `<div class="fld"><label for="nr1">Назначение</label><input id="nr1" class="mono" placeholder="198.51.100.0/24"></div>
     <div><div class="fld"><label for="nr2">Через (шлюз)</label><input id="nr2" class="mono" placeholder="203.0.113.1"></div><div class="hint">Пусто — прямо в интерфейс.</div></div>
     <div class="fld"><label for="nr3">Интерфейс</label><select id="nr3">${devOpts()}</select></div>`,
    `<button class="btn pri" type="button" onclick="LIVE.netAdd('add-route')">Добавить</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>`);
  L.netAdd = async op => {
    const body = op === 'add-addr' ? { op, addr: $('#na1').value.trim(), dev: $('#na2').value } : { op, dst: $('#nr1').value.trim(), via: $('#nr2').value.trim(), dev: $('#nr3').value };
    try { await api('POST', '/api/net/change', body); closeDlg(); await loadNet(); render(); toast('Применено — подтвердите в течение 2 минут'); } catch (e) { toast(e.message); }
  };
  L.netDel = async (kind, x, dev, via) => {
    const body = kind === 'addr' ? { op: 'del-addr', addr: x, dev } : { op: 'del-route', dst: x, dev, via };
    try { await api('POST', '/api/net/change', body); await loadNet(); render(); toast('Применено — подтвердите в течение 2 минут'); } catch (e) { toast(e.message); }
  };
  // Confirm (keep) or revert the held change: POST /api/net/confirm|revert.
  L.netHeld = async what => {
    try { await api('POST', '/api/net/' + what, { id: L.net.pending.id }); toast(what === 'confirm' ? 'Изменение сохранено' : 'Изменение откачено'); } catch (e) { toast(e.message); }
    await loadNet(); render();
  };
  /* ── Network and IP: external channels and exit rules ── */
  // /api/channels returns, in one answer: the channels (upstream connections:
  // wg WireGuard, sstp, ovpn OpenVPN, zt ZeroTier, px HTTP/HTTPS/SOCKS5 proxy,
  // xr Xray link), their live status, the exit rules (which members leave by
  // which priority list), the priority lists ("prios") and the address lists.
  // Most writes answer with the same whole object, which replaces L.ch.
  L.ch = null;
  const CT = { wg: 'WireGuard', sstp: 'SSTP', ovpn: 'OpenVPN', zt: 'ZeroTier', px: 'Прокси', xr: 'Xray' };
  const STW = { up: ['работает', 'ok'], connecting: ['подключается…', 'busy'], down: ['не работает', 'warn'], nolink: ['нет связи', 'warn'], off: ['выключен', ''], denied: ['ждёт авторизации', 'warn'] };
  // loadChannels skips the request when the data is under 5 s old and shares
  // one request between callers that ask at the same time. The package list
  // is needed too: which channel kinds are shown depends on installed clients.
  let chPend = null, chAt = 0;
  async function loadChannels() {
    if (L.ch && Date.now() - chAt < 5000) return;
    if (chPend) return chPend;
    chPend = (async () => {
      try {
        L.ch = await api('GET', '/api/channels');
        chAt = Date.now();
      } catch (e) {
        toast('Каналы не прочитаны: ' + e.message);
        L.ch = L.ch || { channels: [], status: [], rules: { rules: [], default: 'direct' }, prios: [], lists: [] };
      } finally { chPend = null; }
      if (!L.pk) loadPackages().then(() => {
        if (S.route === 'channels' || S.route === 'network' || S.route === 'iface-priorities' || S.route === 'adapters' || S.route === 'addrs') render();
      });
    })();
    return chPend;
  }
  const pkgHas = k => !!(L.pk && L.pk.packages.some(p => p.key === k && p.installed));
  const chHas = t => !!(L.ch && L.ch.channels.some(c => c.type === t));
  // A channel kind gets its block when its client package is installed, or
  // when channels of that kind exist anyway (so they stay reachable).
  const showKind = (pkg, ...types) => pkgHas(pkg) || types.some(chHas);
  const chOf = n => L.ch.channels.find(c => c.name === n);
  const stOf = n => (L.ch.status || []).find(s => s.name === n) || { state: 'down' };
  const bytes = n => { n = n || 0; if (n < 1024) return n + ' Б'; const u = ['КБ', 'МБ', 'ГБ', 'ТБ']; let i = -1; do { n /= 1024; i++; } while (n >= 1024 && i < 3); return n.toFixed(n < 10 ? 1 : 0) + ' ' + u[i]; };
  const ago = t => { if (!t) return '—'; const s = Math.round(Date.now() / 1000 - t); return s < 60 ? s + ' с назад' : s < 3600 ? Math.round(s / 60) + ' мин назад' : Math.round(s / 3600) + ' ч назад'; };
  const tt = c => (c && (c.title || c.name)) || '';
  // Priority lists: channels in order, the first working one carries the traffic.
  const prOf = id => (L.ch.prios || []).find(p => p.id === id);
  const lastT = x => x === 'block' ? 'блокировать' : 'напрямую';
  const prName = v => !v || v === 'direct' ? 'напрямую' : v === 'block' ? 'блокировать' : (prOf(v) || {}).title || v;
  // "direct" in a list is the server's own network adapter (its primary
  // address), shown by the device name.
  const isNative = n => n === 'direct';
  const nativeDev = () => ((L.net && L.net.addrs.find(a => a.primary)) || {}).dev || '';
  const connTitle = n => isNative(n) ? (nativeDev() || 'Напрямую') : (tt(chOf(n)) || n);
  const connState = n => {
    if (isNative(n)) {
      const d = nativeDev();
      const st = (L.ch.status || []).find(s => s.name === 'direct');
      const down = st && st.state === 'nolink';
      return `<span class="sub ${d && !down ? 'okt' : ''}"><span class="mono">${esc(d || 'direct')}</span>${down ? ' · адаптер · нет связи' : d ? ' · адаптер · работает' : ' · адаптер'}</span>`;
    }
    const c = chOf(n);
    return c ? chState(c) : `<span class="sub"><span class="mono">${esc(n)}</span></span>`;
  };
  const chUp = n => {
    if (isNative(n)) { const st = (L.ch.status || []).find(s => s.name === 'direct'); return !(st && st.state === 'nolink'); }
    const c = chOf(n); return !!(c && c.on && stOf(n).state === 'up');
  };
  // The entry of a list that carries traffic now: the first one that is up.
  const prLive = use => use.find(chUp);
  const prChain = p => p.use.map(n => `<span class="${chUp(n) ? '' : 'mute'}">${esc(connTitle(n))}</span>`).concat(`<span class="mute">${lastT(p.last)}</span>`).join(' → ');
  const prLink = id => prOf(id) ? `<span class="tail"><a href="#iface-priorities" onclick="event.stopPropagation();LIVE.toPrio('${esc(id)}')">${prChain(prOf(id))}</a></span>` : '';
  function chState(c) {
    const st = stOf(c.name), [t, k] = STW[st.state] || [st.state, ''];
    return `<span class="sub ${st.state === 'up' ? 'okt' : ''}"><span class="mono">${esc(c.name)}</span> · ${esc(t)}${st.detail ? ' · ' + esc(ru(st.detail)) : ''}</span>`;
  }
  const chSw = c => `<label class="sw" onclick="event.stopPropagation()"><input type="checkbox" ${c.on ? 'checked' : ''} ${L.can('network') ? '' : 'disabled'} aria-label="Включён" onchange="LIVE.chSwitch('${c.name}',this.checked)"><i></i></label>`;
  const chName = c => `<td>${chSw(c)}<span style="margin-left:10px"><b>${esc(tt(c))}</b>${chState(c)}</span></td>`;
  const chDel = c => L.can('network') ? `<td class="r"><div class="cell-acts"><button class="icb del" type="button" aria-label="Удалить канал" onclick="event.stopPropagation();LIVE.chAskDel('${c.name}')">${ic('i-trash')}</button></div></td>` : '<td></td>';
  // chTable draws the table of one channel kind; columns differ per kind
  // (SSTP and OpenVPN share one table). A row opens the channel dialog.
  function chTable(types) {
    const rows = L.ch.channels.filter(c => types.includes(c.type)), t = types[0];
    if (!rows.length) return '<p class="mute" style="margin:0">Подключений нет.</p>';
    const cols = {
      wg: [['Подключение', 'Адрес', 'Пир', 'Отправлено', 'Принято', 'Адрес и порт пира', 'Последнее рукопожатие'], (c, s) => `<td class="mono">${esc(c.wg.address)}${c.wg.listen_port ? ':' + c.wg.listen_port : ''}</td><td>${esc((c.wg.peers[0] || {}).name || '—')}</td><td class="num">${bytes(s.tx)}</td><td class="num">${bytes(s.rx)}</td><td class="mono">${esc(s.endpoint || (c.wg.peers[0] || {}).endpoint || '—')}</td><td>${esc(ago(s.handshake))}</td>`],
      sstp: [['Подключение', 'Тип VPN', 'Сервер', 'Отправлено', 'Принято', 'Адрес'], (c, s) => `<td>${c.type === 'sstp' ? 'SSTP' : 'OpenVPN'}</td><td class="mono">${esc(c.type === 'sstp' ? c.sstp.server : ((c.ovpn.config.match(/^\s*remote\s+(\S+)(?:\s+(\d+))?/m) || []).slice(1).filter(Boolean).join(':') || '—'))}</td><td class="num">${bytes(s.tx)}</td><td class="num">${bytes(s.rx)}</td><td class="mono">${esc((s.addrs || [])[0] || '—')}</td>`],
      zt: [['Подключение', 'Сеть', 'ID сети', 'Локальный ID', 'IP-адрес', 'Отправлено', 'Принято'], (c, s) => `<td>${esc(s.net_name || '—')}</td><td class="mono">${esc(c.zt.network)}</td><td class="mono">${esc(s.node_id || '—')}</td><td class="mono">${esc((s.addrs || [])[0] || '—')}</td><td class="num">${bytes(s.tx)}</td><td class="num">${bytes(s.rx)}</td>`],
      px: [['Подключение', 'Тип', 'Адрес', 'Вход', 'Отправлено', 'Принято', 'Через'], (c, s) => `<td>${{ http: 'HTTP', https: 'HTTPS', socks5: 'SOCKS5' }[c.px.kind]}</td><td class="mono">${esc(c.px.addr)}</td><td>${c.px.user ? 'логин' : 'нет'}</td><td class="num">${bytes(s.tx)}</td><td class="num">${bytes(s.rx)}</td><td>${c.via ? `<b>${esc(c.via)}</b>` : '<span class="mute">напрямую</span>'}</td>`],
      xr: [['Подключение', 'Сервер', 'Через', 'Отправлено', 'Принято'], (c, s) => `<td class="mono">${esc(xrServer(c.xr.link))}</td><td>${c.via ? `<b>${esc(c.via)}</b>` : '<span class="mute">напрямую</span>'}</td><td class="num">${bytes(s.tx)}</td><td class="num">${bytes(s.rx)}</td>`],
    }[t === 'ovpn' ? 'sstp' : t];
    return table(cols[0].concat([{ t: '', r: 1 }]), rows.map(c => `<tr class="click" onclick="LIVE.openChan('${c.name}')">${chName(c)}${cols[1](c, stOf(c.name))}${chDel(c)}</tr>`).join(''));
  }
  const xrServer = l => { const m = String(l).match(/@([^?#/]+)/); return m ? m[1] : '—'; };
  // The "External channels" page: one block per channel kind, then the exit
  // rules and the channels that accept incoming connections.
  function channelsView() {
    if (!L.ch) { loadChannels().then(() => { if (S.route === 'channels' || S.route === 'network') render(); }); return '<p class="mute">Загружаю…</p>'; }
    const add = (t, l, x = '') => L.can('network') ? `<div class="acts"><button class="btn" type="button" onclick="LIVE.openChan('new:${t}')">${ic('i-plus')}${l}</button>${x}</div>` : '';
    const missing = L.pk ? [['wireguard', 'WireGuard'], ['openvpn', 'OpenVPN'], ['zerotier', 'ZeroTier'], ['xray', 'Xray']].filter(([k]) => !pkgHas(k)).map(x => x[1]) : [];
    let h = `<p class="blk-d">Разделы — по установленным VPN-клиентам. SSTP и прокси встроены в loft.${missing.length ? ` ${missing.join(', ')} появятся после установки пакета в <a href="#packages">Пакетах</a>.` : ''}</p>`;
    if (showKind('wireguard', 'wg')) h += blk('WireGuard', 'Канал к провайдеру VPN или своему серверу. Можно загрузить файл .conf от провайдера.', add('wg', 'Добавить подключение', L.can('network') ? `<label class="btn" style="cursor:pointer">${ic('i-up')}Загрузить из файла<input type="file" accept=".conf,text/plain" hidden onchange="LIVE.wgFile(this)"></label>` : '') + chTable(['wg']));
    h += blk('VPN-подключения', pkgHas('openvpn') ? 'Подключения к удалённым сетям по SSTP и OpenVPN.' : 'Подключения к удалённым сетям по SSTP.', add('vpn', 'Добавить подключение') + chTable(['sstp', 'ovpn']));
    if (showKind('zerotier', 'zt')) h += blk('Сети ZeroTier', 'Подключение к сети ZeroTier по 16-значному ID сети. Новому участнику может понадобиться авторизация у администратора сети.', add('zt', 'Добавить подключение') + chTable(['zt']));
    h += blk('Прокси-подключения', 'Выход через прокси-сервер по HTTP, HTTPS или SOCKS5. Можно пользоваться само по себе или как первым звеном цепочки для Xray.', add('px', 'Добавить подключение') + chTable(['px']));
    if (showKind('xray', 'xr')) h += blk('Xray', 'Канал по ссылке vless://, trojan:// или ss://. «Через» — канал, через который Xray подключается к своему серверу.', add('xr', 'Добавить подключение') + chTable(['xr']));
    h += rulesBlock() + acceptBlock();
    return h;
  }
  function ruleText(r) {
    const what = { member: `Участник <b>${esc(r.value)}</b>`, tag: `Участники с тегом <b>${esc(r.value)}</b>`, vlan: `Сегмент <b>${esc(segTitle(r.value))}</b>`, list: `Адреса из списка <b class="mono">${esc(r.value)}</b>` }[r.match];
    return `${what} → <b>${esc(prName(r.via))}</b>`;
  }
  // Exit rules: checked top to bottom, the first match picks the priority
  // list (or "direct" / "block") for a member, tag, segment or address list.
  // Traffic that matches no rule follows the default policy.
  function rulesBlock() {
    const R = L.ch.rules.rules, own = L.can('network');
    const tail = r => prLink(r.via);
    const acts = i => own ? `<span class="cell-acts"><button class="icb" type="button" aria-label="Выше" ${i ? '' : 'disabled'} onclick="event.stopPropagation();LIVE.ruleMove(${i},-1)">↑</button><button class="icb" type="button" aria-label="Ниже" ${i < R.length - 1 ? '' : 'disabled'} onclick="event.stopPropagation();LIVE.ruleMove(${i},1)">↓</button><button class="icb del" type="button" aria-label="Удалить правило" onclick="event.stopPropagation();LIVE.ruleDel(${i})">${ic('i-trash')}</button></span>` : '';
    const def = L.ch.rules.default || 'default';
    return blk('Правила выхода', 'Проверяются сверху вниз, срабатывает первое подходящее, и трафик уходит по выбранной политике. Сам сервер — панель, обновления, почта — всегда выходит напрямую.',
      (own ? `<div class="acts"><button class="btn" type="button" onclick="LIVE.openRule(-1)">${ic('i-plus')}Добавить правило</button></div>` : '') +
      `<div class="rules">${R.map((r, i) => `<div class="rule ${own ? 'click' : ''}" ${own ? `onclick="LIVE.openRule(${i})"` : ''}><span class="n">${i + 1}</span><span>${ruleText(r)}</span>${tail(r)}${acts(i)}</div>`).join('')}
       <div class="rule" style="background:var(--bg)"><span class="n">∗</span><span>Политика по умолчанию → <b>${esc(prName(def))}</b></span>${prLink(def)}</div></div>
       <p class="hint">ICMP (ping) и DNS-запросы к ноде идут напрямую.</p>`);
  }
  // Channels with "accept" on: the channel's external IP becomes one more
  // address of the server, and the node listens on it too.
  function acceptBlock() {
    const a = L.ch.channels.filter(c => c.accept);
    if (!a.length) return '';
    return blk('Приём через канал', 'Внешний IP канала становится адресом сервера; ответы уходят тем же каналом. Только для каналов со своим внешним IP.',
      a.map(c => { const s = stOf(c.name); return `<div class="card"><dl class="kv"><div><dt>Канал</dt><dd>${esc(tt(c))}</dd></div><div><dt>Внешний адрес</dt><dd class="mono">${esc(s.external_ip || '—')}</dd></div><div><dt>Адрес в канале</dt><dd class="mono">${esc((s.addrs || [])[0] || '—')}</dd></div><div><dt>Слушают</dt><dd>нода loft :443</dd></div></dl></div>`; }).join(''));
  }

  /* channel dialogs */
  // Link check: the node probes through the channel; while it fails, priority lists skip it.
  const chCheck = c => {
    const k = c.check || {}, kind = k.kind || 'off', ping = ['wg', 'ovpn', 'zt'].includes(c.type);
    const need = kind === 'ping' || kind === 'tcp' || kind === 'tls';
    const modes = PC_MODES.filter(([v]) => v !== 'ping' || ping).map(([v, l]) => `<option value="${v}" ${kind === v ? 'selected' : ''}>${l}</option>`).join('');
    return `<div class="dlg-sec">Проверка доступности интернета (Ping Check)</div>
     <div class="fld"><label for="ck">Режим</label><select id="ck" onchange="$('#ckf').hidden=this.value==='off';$('#ckw').hidden=!(this.value==='ping'||this.value==='tcp'||this.value==='tls')">${modes}</select></div>
     <div id="ckf" ${kind === 'off' ? 'hidden' : ''} style="display:flex;flex-direction:column;gap:18px">
      <div class="fld"><label for="ckb">Периодичность проверки, сек</label><input id="ckb" class="num" value="${k.every || 10}"></div>
      <div class="fld"><label for="ckc">Порог срабатывания</label><input id="ckc" class="num" value="${k.fails || 5}"></div>
      <div id="ckw" ${need ? '' : 'hidden'}><div class="fld"><label for="cka">Проверять IP-адрес или домен</label><input id="cka" class="mono" value="${esc(k.probe || '')}" placeholder="1.1.1.1 или example.com"></div>
       <div class="hint">Для TCP без порта берётся 80, для TLS — 443.</div></div>
     </div>`;
  };
  // "Connect through": a proxy or Xray channel may reach its own server
  // through another channel (a chain).
  const chVia = (id, self, kinds, cur, hint) => `<div><div class="fld"><label for="${id}">Подключаться через</label><select id="${id}"><option value="">Любое интернет-подключение</option>${L.ch.channels.filter(c => c.name !== self && kinds.includes(c.type)).map(c => `<option value="${esc(c.name)}" ${cur === c.name ? 'selected' : ''}>${esc(tt(c))} · ${CT[c.type]}</option>`).join('')}</select></div>${hint ? `<div class="hint">${hint}</div>` : ''}</div>`;
  const chHead = (c, nw) => `<div><div class="fld"><label for="c1">Имя подключения</label><input id="c1" value="${esc(c.title || c.name || '')}" placeholder="Например, Офис в Амстердаме" maxlength="40"></div>${nw ? '' : '<div class="hint">Как подключение называется в панели. Системное имя: <span class="mono">' + esc(c.name) + '</span>.</div>'}</div>
    <label class="chk"><input id="c0" type="checkbox" ${nw || c.exit ? 'checked' : ''}><span>Использовать для выхода в интернет<span class="hint" style="display:block;margin:0">Канал можно поставить в списки приоритетов.</span></span></label>`;
  const chFoot = nw => `<button class="btn pri" type="button" onclick="LIVE.chSave()">${nw ? 'Добавить' : 'Сохранить'}</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>`;
  const advBox = x => `<details class="adv"><summary>Дополнительные настройки</summary><div style="display:flex;flex-direction:column;gap:18px;margin-top:16px">${x}</div></details>`;
  const pwF = (id, label, has) => `<div><div class="fld"><label for="${id}">${label}</label><input id="${id}" type="password" autocomplete="new-password" placeholder="${has ? 'сохранён' : ''}" data-pw-optional></div>${has ? '<div class="hint">Пусто — оставить сохранённый.</div>' : ''}</div>`;
  let D = null; // the channel being edited
  // openChan opens the channel dialog. id is a channel name, or "new:<kind>"
  // for a new one ("new:vpn" lets the user pick SSTP or OpenVPN). D is a deep
  // copy, so Cancel leaves L.ch untouched. Secrets never come back from the
  // server: only has_password / has_key / has_psk flags do.
  L.openChan = id => {
    const nw = id.startsWith('new:');
    const t0 = nw ? id.slice(4) : chOf(id).type;
    const t = t0 === 'vpn' ? 'sstp' : t0;
    D = nw ? { _nw: true, type: t, on: true, exit: true, wg: { address: '', peers: [{ allowed_ips: ['0.0.0.0/0'], keepalive: 25 }] }, sstp: { auth: 'auto' }, ovpn: { routes: false }, zt: { managed: true }, px: { kind: 'socks5', udp: 'direct' }, xr: {} } : JSON.parse(JSON.stringify(chOf(id)));
    drawChan(nw, t0 === 'vpn');
  };
  // drawChan draws the dialog fields for D's kind. It is called again after
  // edits that change the form (peer added, VPN type switched), so the
  // values typed so far are read back into D first (see readChan).
  function drawChan(nw, vpnPick) {
    const c = D, t = c.type, title = nw ? 'Новое подключение · ' + (t === 'sstp' || t === 'ovpn' ? 'VPN' : CT[t]) : 'Подключение ' + esc(tt(c));
    let body = chHead(c, nw), sub = '';
    if (t === 'sstp' || t === 'ovpn') {
      sub = 'Данные, выданные администратором VPN-сервера.';
      if (nw) body += `<div class="fld"><label for="vt">Тип (протокол)</label><select id="vt" onchange="LIVE.vpnType(this.value)"><option value="sstp" ${t === 'sstp' ? 'selected' : ''}>SSTP — встроен в loft</option>${pkgHas('openvpn') ? `<option value="ovpn" ${t === 'ovpn' ? 'selected' : ''}>OpenVPN — пакет OpenVPN-клиент</option>` : ''}</select></div>`;
      if (t === 'sstp') body += `<div class="fld"><label for="s1">Адрес сервера</label><input id="s1" class="mono" value="${esc(c.sstp.server || '')}" placeholder="vpn.example.org[:443]"></div>
        <div class="fld"><label for="s2">Имя пользователя</label><input id="s2" value="${esc(c.sstp.user || '')}" autocomplete="off"></div>${pwF('s3', 'Пароль', c.sstp.has_password)}
        <div><div class="fld"><label for="s4">Тип аутентификации</label><select id="s4">${[['auto', 'Авто'], ['mschapv2', 'MS-CHAP v2'], ['pap', 'PAP']].map(([k, l]) => `<option value="${k}" ${(c.sstp.auth || 'auto') === k ? 'selected' : ''}>${l}</option>`).join('')}</select></div><div class="hint">Клиент SSTP в loft умеет MS-CHAP v2 и PAP.</div></div>
        <label class="chk"><input id="s5" type="checkbox" ${c.sstp.insecure ? 'checked' : ''}>Не проверять сертификат сервера</label>
        ${advBox(chCheck(c))}`;
      else body += `<div><div class="fld"><label for="o1">Конфигурация OpenVPN</label><textarea id="o1" class="mono ta" rows="6" placeholder="Вставьте содержимое файла .ovpn">${esc(c.ovpn.config || '')}</textarea></div><div class="acts" style="margin:10px 0 0"><label class="btn sm" style="cursor:pointer">${ic('i-up', 16)}Загрузить .ovpn<input type="file" accept=".ovpn,.conf,text/plain" hidden onchange="LIVE.fileInto(this,'#o1')"></label></div></div>
        <div class="fld"><label for="o2">Имя пользователя</label><input id="o2" value="${esc(c.ovpn.user || '')}" placeholder="если требует сервер" autocomplete="off"></div>${pwF('o3', 'Пароль', c.ovpn.has_password)}
        <label class="chk"><input id="ca" type="checkbox" ${c.accept ? 'checked' : ''}>Принимать входящие на внешний IP канала</label>
        ${advBox(`<label class="chk"><input id="o4" type="checkbox" ${c.ovpn.routes ? 'checked' : ''}><span>Получать маршруты от удалённой стороны<span class="hint" style="display:block;margin:0">Маршрут по умолчанию от сервера не берётся никогда.</span></span></label>${chCheck(c)}`)}`;
    } else if (t === 'px') {
      sub = 'Данные, выданные администратором прокси-сервера. Многие прокси передают только TCP.';
      body += `<div class="fld"><label for="p1">Тип (протокол)</label><select id="p1">${[['http', 'HTTP'], ['https', 'HTTPS'], ['socks5', 'SOCKS5']].map(([k, l]) => `<option value="${k}" ${c.px.kind === k ? 'selected' : ''}>${l}</option>`).join('')}</select></div>
        <div class="fld"><label for="p2">Адрес прокси-сервера</label><input id="p2" class="mono" value="${esc(c.px.addr || '')}" placeholder="адрес:порт"></div>
        <div class="fld"><label for="p3">Тип аутентификации</label><select id="p3" onchange="$('#pAuth').hidden=this.value==='n'"><option value="n">Не использовать</option><option value="a" ${c.px.user ? 'selected' : ''}>Логин и пароль</option></select></div>
        <div id="pAuth" ${c.px.user ? '' : 'hidden'} style="display:flex;flex-direction:column;gap:18px"><div class="fld"><label for="p4">Имя пользователя</label><input id="p4" value="${esc(c.px.user || '')}" autocomplete="off"></div>${pwF('p5', 'Пароль', c.px.has_password)}</div>
        ${advBox(`${chVia('cv', c.name, ['wg', 'ovpn', 'zt', 'px', 'sstp'], c.via, '')}
          <div><div class="fld"><label for="p7">UDP</label><select id="p7">${[['direct', 'Напрямую'], ['proxy', 'Через прокси (только SOCKS5, если сервер умеет)'], ['block', 'Блокировать']].map(([k, l]) => `<option value="${k}" ${(c.px.udp || 'direct') === k ? 'selected' : ''}>${l}</option>`).join('')}</select></div><div class="hint">Так пойдут DNS и QUIC участников, у которых выход через этот прокси.</div></div>
          ${chCheck(c)}`)}`;
    } else if (t === 'xr') {
      sub = 'Ссылка от провайдера или своего сервера Xray.';
      body += `<div><div class="fld"><label for="x1">Ссылка</label><input id="x1" class="mono" value="${esc(c.xr.link || '')}" onchange="LIVE.xrParse()"></div><div class="hint">vless://, trojan:// или ss://.</div></div><div id="xkv"></div>
        ${chVia('cv', c.name, ['wg', 'ovpn', 'zt', 'px'], c.via, 'Цепочка: Xray подключается к своему серверу через другой канал.')}
        ${chCheck(c)}`;
    } else if (t === 'zt') {
      sub = 'Введите 16-значный ID сети ZeroTier. Новому участнику может понадобиться авторизация у администратора сети — в ZeroTier Central или в своём контроллере.';
      body += `<div><div class="fld"><label for="z1">ID сети</label><input id="z1" class="mono" value="${esc(c.zt.network || '')}" maxlength="16" placeholder="16 шестнадцатеричных знаков"></div>${nw ? '' : `<div class="hint">Сеть: <b>${esc(stOf(c.name).net_name || '—')}</b> · локальный ID <span class="mono">${esc(stOf(c.name).node_id || '—')}</span></div>`}</div>
        <label class="chk"><input id="ca" type="checkbox" ${c.accept ? 'checked' : ''}>Принимать входящие на внешний IP канала</label>
        ${advBox(`<label class="chk"><input id="z2" type="checkbox" ${c.zt.managed ? 'checked' : ''}><span>Получать адреса и маршруты от сети<span class="hint" style="display:block;margin:0">Маршрут по умолчанию из сети не берётся никогда.</span></span></label>${chCheck(c)}`)}`;
    } else {
      sub = 'Данные от провайдера VPN или из файла .conf.';
      const w = c.wg;
      body += `<label class="chk"><input id="ca" type="checkbox" ${c.accept ? 'checked' : ''}>Принимать входящие на внешний IP канала</label>
        <div><div class="fld"><label for="c2">Частный ключ</label><input id="c2" class="mono" type="password" value="${esc(w.private_key || '')}" placeholder="${w.has_key ? 'частный ключ установлен' : ''}" data-pw-optional></div>
        <button class="btn sm" type="button" style="margin-top:10px" onclick="LIVE.wgGen()">Генерация пары ключей</button></div>
        <div><div class="fld"><label for="c2p">Публичный ключ</label><input id="c2p" class="mono" readonly value="${esc(w.public_key || '')}"></div><div class="hint">Передайте его администратору сервера.</div></div>
        <div class="fld"><label for="c3">Адрес в туннеле</label><input id="c3" class="mono" value="${esc(w.address || '')}" placeholder="10.8.0.2/24"></div>
        <div class="fld"><label for="c3p">Порт прослушивания</label><input id="c3p" class="num" value="${w.listen_port || ''}" placeholder="случайный"></div>
        ${advBox(`<div class="fld"><label for="cmtu">Размер MTU</label><input id="cmtu" class="num" value="${w.mtu || ''}" placeholder="1420"></div>${chCheck(c)}`)}
        <div class="dlg-sec">Настройка пира</div>
        ${w.peers.map((p, i) => `<div class="peer"><div class="peer-h"><b>Пир ${i + 1}</b>${w.peers.length > 1 ? `<button class="btn sm ghost" type="button" onclick="LIVE.wgPeer(${i})">${ic('i-trash', 16)}Удалить пир</button>` : ''}</div>
          <div class="fld"><label for="w${i}a">Имя пира</label><input id="w${i}a" value="${esc(p.name || '')}"></div>
          <div class="fld"><label for="w${i}b">Публичный ключ</label><input id="w${i}b" class="mono" value="${esc(p.public_key || '')}"></div>
          ${pwF('w' + i + 'c', 'Общий ключ (необязательно)', p.has_psk)}
          <div class="fld"><label for="w${i}d">Адрес и порт пира</label><input id="w${i}d" class="mono" value="${esc(p.endpoint || '')}" placeholder="vpn.example.net:51820"></div>
          <div><div class="fld"><label for="w${i}e">Разрешённые подсети</label><input id="w${i}e" class="mono" value="${esc((p.allowed_ips || []).join(', '))}" placeholder="0.0.0.0/0"></div><div class="hint">0.0.0.0/0 — весь интернет через канал (для правил выхода). Остальные подсети попадут в маршруты сервера.</div></div>
          <div><div class="fld"><label for="w${i}g">Проверка активности, с</label><input id="w${i}g" class="num" value="${p.keepalive || ''}"></div><div class="hint">За NAT нужно 25. Пусто — не слать.</div></div></div>`).join('')}
        <button class="btn sm" type="button" style="align-self:flex-start" onclick="LIVE.wgPeer(-1)">${ic('i-plus', 16)}Добавить пир</button>`;
    }
    dialog(title, sub, body, chFoot(nw));
    if (t === 'xr' && c.xr.link) L.xrParse();
  }
  // read the dialog back into D (what the page has typed so far)
  function readChan() {
    const c = D, v = id => { const e = $('#' + id); return e ? (e.type === 'checkbox' ? e.checked : e.value.trim()) : undefined; };
    if (v('c1') !== undefined) c.title = v('c1');
    c.exit = v('c0');
    if (v('ck') !== undefined) c.check = v('ck') === 'off' ? null : { kind: v('ck'), probe: v('cka'), every: parseInt(v('ckb'), 10) || 0, fails: parseInt(v('ckc'), 10) || 0 };
    if (v('cv') !== undefined) c.via = v('cv');
    if (v('ca') !== undefined) c.accept = v('ca');
    const t = c.type;
    if (t === 'sstp') c.sstp = { server: v('s1'), user: v('s2'), password: $('#s3').value, auth: v('s4'), insecure: v('s5') };
    if (t === 'ovpn') c.ovpn = { config: $('#o1').value, user: v('o2'), password: $('#o3').value, routes: !!v('o4') };
    if (t === 'px') { const auth = v('p3') === 'a'; c.px = { kind: v('p1'), addr: v('p2'), user: auth ? v('p4') : '', password: auth ? $('#p5').value : '', udp: v('p7') }; }
    if (t === 'xr') c.xr = { link: v('x1') };
    if (t === 'zt') c.zt = { network: v('z1'), managed: !!v('z2') };
    if (t === 'wg') {
      const w = c.wg;
      w.private_key = $('#c2').value.trim(); w.address = v('c3'); w.listen_port = parseInt(v('c3p'), 10) || 0; w.mtu = parseInt(v('cmtu') || '', 10) || 0;
      w.peers = w.peers.map((p, i) => ({ name: v(`w${i}a`), public_key: v(`w${i}b`), psk: $(`#w${i}c`).value.trim(), endpoint: v(`w${i}d`),
        allowed_ips: v(`w${i}e`).split(/[\s,]+/).filter(Boolean), keepalive: parseInt(v(`w${i}g`), 10) || 0, has_psk: p.has_psk }));
    }
  }
  L.vpnType = t => { readChan(); D.type = t; drawChan(true, true); };
  L.wgPeer = i => { readChan(); if (i < 0) D.wg.peers.push({ allowed_ips: ['0.0.0.0/0'], keepalive: 25 }); else D.wg.peers.splice(i, 1); drawChan(!!D._nw); };
  // The server makes a WireGuard key pair (/api/channels/wgkey); the page
  // only fills the fields, nothing is stored until Save.
  L.wgGen = async () => { try { const k = await api('POST', '/api/channels/wgkey', {}); $('#c2').value = k.private; $('#c2p').value = k.public; toast('Пара ключей создана — сохраните подключение'); } catch (e) { toast(e.message); } };
  L.fileInto = (inp, sel) => { const f = inp.files[0]; inp.value = ''; if (!f) return; f.text().then(t => { $(sel).value = t; }); };
  // Show what an Xray link says (protocol, server, security, transport):
  // the server parses it (/api/channels/xray), so a bad link shows its error
  // before Save.
  L.xrParse = async () => {
    const box = $('#xkv'), link = $('#x1').value.trim();
    if (!box || !link) return;
    try {
      const x = await api('POST', '/api/channels/xray', { link });
      box.innerHTML = `<dl class="kv"><div><dt>Протокол</dt><dd>${esc({ vless: 'VLESS', trojan: 'Trojan', shadowsocks: 'Shadowsocks' }[x.protocol])}</dd></div><div><dt>Сервер</dt><dd class="mono">${esc(x.host + ':' + x.port)}</dd></div><div><dt>Защита</dt><dd>${esc({ none: 'нет', tls: 'TLS', reality: 'REALITY' }[x.security] || x.security)}${x.flow ? ' · Vision' : ''}</dd></div><div><dt>Транспорт</dt><dd>${esc(x.transport)}</dd></div></dl>`;
      if (window.I18N) I18N.apply(box);
    } catch (e) { box.innerHTML = `<p class="note-s" style="color:var(--bad)">${esc(e.message)}</p>`; }
  };
  // WireGuard .conf from a provider: open a new channel filled from it.
  L.wgFile = inp => {
    const f = inp.files[0]; inp.value = '';
    if (!f) return;
    f.text().then(t => {
      L.openChan('new:wg');
      const w = D.wg, peers = [];
      let sec = '', p = null;
      for (const raw of t.split(/\r?\n/)) {
        const ln = raw.replace(/#.*/, '').trim();
        const m = ln.match(/^\[(\w+)\]$/);
        if (m) { sec = m[1].toLowerCase(); if (sec === 'peer') peers.push(p = { allowed_ips: [] }); continue; }
        const kv = ln.match(/^(\w+)\s*=\s*(.+)$/);
        if (!kv) continue;
        const k = kv[1].toLowerCase(), val = kv[2].trim();
        if (sec === 'interface') ({ privatekey: () => { w.private_key = val; }, address: () => { w.address = val; }, listenport: () => { w.listen_port = +val; }, mtu: () => { w.mtu = +val; } }[k] || (() => {}))();
        if (sec === 'peer' && p) ({ publickey: () => { p.public_key = val; }, presharedkey: () => { p.psk = val; }, endpoint: () => { p.endpoint = val; }, allowedips: () => { p.allowed_ips = val.split(/\s*,\s*/); }, persistentkeepalive: () => { p.keepalive = +val; } }[k] || (() => {}))();
      }
      if (peers.length) w.peers = peers;
      D.title = f.name.replace(/\.conf$/, '').slice(0, 40);
      drawChan(true);
      toast('Поля заполнены из ' + f.name + ' — проверьте и добавьте');
    });
  };
  // chSave sends the whole channel to /api/channels/save (name '' for a new
  // one: the server picks the system name). The node re-reads its channels.
  // If that reload drops this very connection, the save may still have
  // landed: for a new channel the list is re-read for 5 s, looking for a new
  // channel of this kind and title, before the error is shown.
  L.chSave = once(async () => {
    readChan();
    const c = D, nw = !!c._nw, body = { name: nw ? '' : c.name, title: c.title || '', type: c.type, on: nw ? true : c.on, exit: !!c.exit, accept: !!c.accept, check: c.check || null, via: c.via || '' };
    body[c.type] = c[c.type];
    toast(nw ? 'Добавляю подключение…' : 'Сохраняю…');
    const title = (body.title || '').replace(/\s+/g, ' ').trim();
    const before = new Set((L.ch && L.ch.channels || []).map(x => x.name));
    const landed = v => (v.channels || []).some(x => nw
      ? x.type === body.type && !before.has(x.name) && (!title || x.title === title)
      : x.name === body.name);
    try {
      L.ch = await api('POST', '/api/channels/save', body);
    } catch (e) {
      // Reload of the node can drop the HTTPS session; the helper still writes.
      if (!nw || (!e.offline && e.status !== 0)) { toast(e.message); return; }
      let got = null;
      for (let i = 0; i < 10 && !got; i++) {
        await sleep(500);
        try { const v = await api('GET', '/api/channels'); if (landed(v)) got = v; } catch (_) {}
      }
      if (!got) { toast(e.message); return; }
      L.ch = got;
    }
    chAt = Date.now();
    closeDlg();
    toast('Сохранено — нода перечитала каналы');
    render();
  });
  L.chSwitch = async (n, on) => { const t = tt(chOf(n)); try { L.ch = await api('POST', '/api/channels/switch', { name: n, on }); toast(on ? `«${t}» включён` : `«${t}» выключен`); } catch (e) { toast(e.message); } render(); };
  L.chAskDel = n => dialog(`Удалить подключение «${esc(tt(chOf(n)))}»?`, 'Канал отключится и его настройки удалятся с сервера.', '', `<button class="btn danger" type="button" onclick="LIVE.chDel('${n}')">Удалить</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>`);
  L.chDel = async n => { closeDlg(); try { L.ch = await api('POST', '/api/channels/delete', { name: n }); toast('Подключение удалено'); } catch (e) { toast(e.message); } render(); };

  /* exit rules */
  // The rule list is always sent whole (/api/channels/rules), with the
  // default policy; order matters, the first matching rule wins.
  const saveRules = async (rules, def) => { try { L.ch = await api('POST', '/api/channels/rules', { rules, default: def || L.ch.rules.default || 'direct' }); closeDlg(); toast('Правила сохранены — нода перечитала их'); } catch (e) { toast(e.message); } render(); };
  L.ruleMove = (i, d) => { const r = L.ch.rules.rules.slice(); [r[i], r[i + d]] = [r[i + d], r[i]]; saveRules(r); };
  L.ruleDel = i => { const r = L.ch.rules.rules.slice(); r.splice(i, 1); saveRules(r); };
  const exits = cur => `<option value="direct" ${cur === 'direct' ? 'selected' : ''}>Напрямую</option>${(L.ch.prios || []).map(p => `<option value="${esc(p.id)}" ${cur === p.id ? 'selected' : ''}>${esc(p.title)}</option>`).join('')}<option value="block" ${cur === 'block' ? 'selected' : ''}>Блокировать</option>`;
  // The choices for a rule's "who or what": member ids, tags and segments come
  // from network.conf (NETS); address lists come from node.conf via the server.
  function ruleValues(m) {
    if (m === 'member') return [...new Set(NETS.flatMap(n => n.members.map(x => x.id)))].map(v => [v, v]);
    if (m === 'tag') return [...new Set(NETS.flatMap(n => n.members.flatMap(x => x.tags || [])))].map(v => [v, v]);
    if (m === 'vlan') return segsOf().map(s => [String(s.id), s.id ? s.name + ' · VLAN ' + s.id : s.name]);
    return (L.ch.lists || []).map(v => [v, v]);
  }
  L.ruleMatch = m => { const vals = ruleValues(m); $('#ru2').innerHTML = vals.length ? vals.map(([v, t]) => `<option value="${esc(v)}">${esc(t)}</option>`).join('') : '<option value="">—</option>'; $('#ruH').textContent = m === 'list' && !vals.length ? 'В node.conf нет списков адресов (lists).' : m === 'tag' && !vals.length ? 'Ни у одного участника нет тегов.' : m === 'vlan' && !vals.length ? 'Сегментов пока нет.' : ''; };
  L.openRule = i => {
    const r = i >= 0 ? L.ch.rules.rules[i] : { match: 'member', value: '', via: ((L.ch.prios || []).find(p => p.id !== 'default') || prOf('default') || {}).id || 'direct' };
    const vals = ruleValues(r.match);
    dialog(i >= 0 ? `Правило ${i + 1}` : 'Новое правило', 'Чей трафик и куда он выходит.',
      `<div class="fld"><label for="ru1">Кого касается</label><select id="ru1" onchange="LIVE.ruleMatch(this.value)">${[['member', 'Участник сети'], ['tag', 'Участники с тегом'], ['vlan', 'Сегмент'], ['list', 'Адреса из списка']].map(([k, l]) => `<option value="${k}" ${r.match === k ? 'selected' : ''}>${l}</option>`).join('')}</select></div>
       <div><div class="fld"><label for="ru2">Кто или что</label><select id="ru2">${vals.map(([v, t]) => `<option value="${esc(v)}" ${v === r.value ? 'selected' : ''}>${esc(t)}</option>`).join('') || '<option value="">—</option>'}</select></div><div class="hint" id="ruH"></div></div>
       <div><div class="fld"><label for="ru3">Политика</label><select id="ru3">${exits(r.via)}</select></div>${(L.ch.prios || []).length ? '' : '<div class="hint">Политик пока нет — их создают в «Приоритетах подключений».</div>'}</div>`,
      `<button class="btn pri" type="button" onclick="LIVE.ruleSave(${i})">${i >= 0 ? 'Сохранить' : 'Добавить'}</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>`);
  };
  L.ruleSave = i => {
    const r = { match: $('#ru1').value, value: $('#ru2').value, via: $('#ru3').value };
    if (!r.value) { toast('Выберите, кого касается правило'); return; }
    const all = L.ch.rules.rules.slice();
    if (i >= 0) all[i] = r; else all.push(r);
    saveRules(all);
  };
  /* ── connection priorities: lists of channels and who leaves by which ── */
  // A policy (a "prio" on the server) is an ordered list of connections. In
  // failover mode the first working one carries the traffic; in multipath
  // mode ("multi") new connections are spread over all working ones. "last"
  // says what happens when none works: go direct or block. Per-connection
  // speed limits are shared by everyone using the policy.
  // Keep the same IDs in both tabs and in the exit rules. "direct" is
  // an explicit route, separate from the "default" policy.
  const modeT = p => p.multi ? 'Многопутевой режим' : 'Режим резервирования';
  const limT = (p, n) => { const l = (p.limits || {})[n]; return l && (l.in || l.out) ? [l.in ? `↓ ${l.in} Мбит/с` : '', l.out ? `↑ ${l.out} Мбит/с` : ''].filter(Boolean).join(' · ') : '—'; };
  const DRAG = `<span class="drag" aria-hidden="true">${'<i></i>'.repeat(6)}</span>`;
  let dragCh = null, dragChip = null;
  const prioSys = id => ['default', 'direct', 'block'].includes(id);
  const ownPrios = () => (L.ch.prios || []).filter(p => p.id !== 'default');
  function prioPage() {
    if (!L.ch) { loadChannels().then(() => { if (S.route === 'iface-priorities') render(); }); return pageHead('Приоритеты подключений', '') + '<p class="mute">Загружаю…</p>'; }
    if (!L.net) loadNet().then(() => { if (S.route === 'iface-priorities') render(); });
    const t = S.tab.prio || 'lists';
    const P = ownPrios();
    if (t !== 'use' && prioSys(S.prio)) S.prio = 'default';
    if (!prioSys(S.prio) && !P.some(p => p.id === S.prio)) S.prio = 'default';
    return pageHead('Приоритеты подключений', 'Политика — набор подключений для выхода в интернет и кто ею пользуется. Политика по умолчанию включает адаптер сервера и все каналы с выходом; участники без назначения идут по ней. Дополнительные политики — резервирование или многопутевая передача по выбранным каналам.') +
      `<div class="tabs" role="tablist">${[['lists', 'Политики доступа в интернет', 'iface-priorities'], ['use', 'Применение политик', 'iface-priorities/use']].map(([k, x, h]) => `<button class="tab ${t === k ? 'on' : ''}" role="tab" aria-selected="${t === k}" type="button" onclick="location.hash='${h}'">${x}</button>`).join('')}</div>` +
      (t === 'use' ? prioUse() : prioLists());
  }
  // The side list of policies. On the "use" tab (dropId) each entry is a drop
  // target for chips and shows how many consumers it has (count).
  function prioSide(own, count, dropId) {
    const P = ownPrios();
    const n = id => count ? ` <span class="mute">(${count(id)})</span>` : '';
    const drop = id => !dropId ? '' : `role="button" tabindex="0" onkeydown="if(event.target===this && (event.key==='Enter'||event.key===' ')){event.preventDefault();this.click()}" ` + (dropId && own ? `ondragover="event.preventDefault()" ondrop="event.preventDefault();LIVE.chipDrop('${esc(id)}')"` : '');
    const sys = (id, title, sub) => `<div class="pl-item ${S.prio === id ? 'on' : ''}" onclick="LIVE.prioPick('${id}')" ${drop(id)}><div><b>${title}${n(id)}</b><span class="sub">${sub}</span></div></div>`;
    const item = (p, i) => S.prioEdit === p.id && !dropId ? `<div class="pl-item on edit"><div class="fld"><label for="pe1">Название политики</label><input id="pe1" value="${esc(p.title)}" maxlength="40"></div>
        <label class="chk"><input id="pe2" type="checkbox" ${p.multi ? 'checked' : ''}><span>Многопутевая передача<span class="hint" style="display:block;margin:0">Соединения расходятся по всем работающим каналам политики, а не идут в первый.</span></span></label>
        <div class="acts" style="margin:0"><button class="btn sm pri" type="button" onclick="LIVE.prioRename()">Сохранить</button><button class="btn sm" type="button" onclick="S.prioEdit=null;render()">Отменить</button></div></div>`
      : `<div class="pl-item ${p.id === S.prio ? 'on' : ''}" onclick="LIVE.prioPick('${esc(p.id)}')" ${drop(p.id)}><div><b>${esc(p.title)}${n(p.id)}</b><span class="sub">${modeT(p)}</span></div>
        ${p.id === S.prio && own && !dropId ? `<span class="cell-acts"><button class="icb" type="button" aria-label="Изменить" onclick="event.stopPropagation();S.prioEdit='${esc(p.id)}';render()">${ic('i-edit')}</button><button class="icb del" type="button" aria-label="Удалить политику" ${prUsed(p.id) ? 'disabled title="Выбрана в правилах выхода"' : ''} onclick="event.stopPropagation();LIVE.prioAskDel()">${ic('i-trash')}</button></span>` : ''}</div>`;
    const defP = prOf('default');
    const block = (S.tab.prio || 'lists') === 'use' ? sys('block', 'Без доступа в интернет', 'интернет закрыт') : '';
    return `<div class="pl-side">${sys('default', 'Политика по умолчанию', defP ? modeT(defP) : 'выход напрямую')}${P.map(item).join('')}${dropId ? sys('direct', 'Напрямую', 'Без политики') : ''}${block}${own ? `<div class="pl-add"><button class="btn" type="button" onclick="LIVE.prioNew()">${ic('i-plus')}Добавить политику</button></div>` : ''}</div>`;
  }
  // A policy picked by an exit rule (or as the default) cannot be deleted.
  const prUsed = id => L.ch.rules.rules.some(r => r.via === id) || (L.ch.rules.default || 'default') === id;
  // The "lists" tab: the chosen policy's connections in order (ticked, can be
  // dragged), then the other connections that may be used for exit (unticked).
  function prioLists() {
    const own = L.can('network'), wrap = (main, extra) => `<div class="pl-wrap"><div class="pl-head"><span>Политика</span><span>Подключение</span><span>Ограничение скорости</span></div>${prioSide(own)}<div class="pl-main">${main}${extra || ''}</div></div>`;
    const p = prCur();
    if (!p) return wrap('<p class="mute" style="padding:16px">Политика не найдена.</p>');
    const use = prUse(p);
    const live = prLive(use);
    const extra = L.ch.channels.filter(c => c.exit || p.use.includes(c.name) || use.includes(c.name)).map(c => c.name);
    const avail = ['direct'].concat(extra);
    const order = use.concat(avail.filter(n => !use.includes(n)));
    const rows = order.map(n => {
      const on = use.includes(n), st = isNative(n) ? (nativeDev() ? 'up' : 'down') : stOf(n).state;
      const dnd = own && on ? `draggable="true" ondragstart="LIVE.pdDrag('${esc(n)}')" ondragover="event.preventDefault()" ondrop="event.preventDefault();LIVE.pdDrop('${esc(n)}')"` : '';
      return `<div class="pl-row ${on ? '' : 'off'}" ${dnd}>${on && own ? DRAG : '<span class="drag"></span>'}<label class="chk"><input type="checkbox" ${on ? 'checked' : ''} ${own ? '' : 'disabled'} aria-label="Использовать" onchange="LIVE.pdUse('${esc(n)}',this.checked)"></label><span class="dot ${st === 'up' ? 'on' : ''}"></span>
        <div class="pl-name"><b>${esc(connTitle(n))}</b>${n === live && !p.multi ? ' <span class="pill ok">сейчас</span>' : ''}${connState(n)}</div>
        <div class="pl-lim">${on && !isNative(n) ? limT(p, n) : ''}</div><div>${on && own && !isNative(n) ? `<button class="icb" type="button" aria-label="Ограничение скорости" onclick="LIVE.prioLim('${esc(n)}')">${ic('i-edit')}</button>` : ''}</div></div>`;
    }).join('') || '<p class="mute" style="padding:16px">Нет подключений с «Использовать для выхода в интернет».</p>';
    const now = p.multi ? 'Многопутевая передача: новые соединения раскладываются по работающим каналам по очереди.' : live ? `Сейчас трафик идёт через <b>${esc(connTitle(live))}</b>.` : `Ни один канал не работает — трафик ${p.last === 'block' ? 'блокируется' : 'идёт напрямую'}.`;
    const hostHint = S.prio === 'default' ? '<p class="hint" style="margin:0">Сам сервер — панель, обновления, почта — всегда выходит напрямую.</p>' : '';
    const saveBar = own && prioDirty(p) ? `<div class="pl-save"><button class="btn pri" type="button" onclick="LIVE.prioSave()">Сохранить</button><button class="btn" type="button" onclick="LIVE.prioCancel()">Отменить</button></div>` : '';
    return wrap(rows, `<div class="pl-foot"><label class="chk"><input type="checkbox" ${p.auto ? 'checked' : ''} ${own ? '' : 'disabled'} onchange="LIVE.prioSet({auto:this.checked})">Добавлять новые подключения автоматически</label>
        <div class="fld" style="max-width:360px"><label for="pr2">Если ни один не работает</label><select id="pr2" ${own ? '' : 'disabled'} onchange="LIVE.prioSet({last:this.value})"><option value="direct" ${p.last === 'direct' ? 'selected' : ''}>Выходить напрямую</option><option value="block" ${p.last === 'block' ? 'selected' : ''}>Блокировать</option></select></div>
        <p class="hint" style="margin:0">${now} Порядок — перетаскиванием. Проверка связи — в окне канала во «Внешних каналах».</p>${hostHint}${saveBar}</div>`);
  }
  // Order and “use” ticks stay local until Save; auto, last, limits and rename still go at once.
  // The local edit lives in S.prioDraft ({id, use}); it is dropped as soon as
  // it equals the stored order again. /api/channels/prio takes the whole
  // policy (id '' makes a new one).
  const prioPost = async (body, msg) => {
    try { L.ch = await api('POST', '/api/channels/prio', body); closeDlg(); toast(msg); return true; } catch (e) { toast(e.message); return false; } finally { render(); }
  };
  const prCur = () => (L.ch.prios || []).find(p => p.id === S.prio);
  const sameUse = (a, b) => a.length === b.length && a.every((x, i) => x === b[i]);
  const prUse = p => (S.prioDraft && p && S.prioDraft.id === p.id) ? S.prioDraft.use : (p.use || []);
  const prioDirty = p => !!(p && S.prioDraft && S.prioDraft.id === p.id && !sameUse(S.prioDraft.use, p.use || []));
  const prioTouch = use => {
    const p = prCur();
    if (!p) return;
    S.prioDraft = sameUse(use, p.use || []) ? null : { id: p.id, use: use.slice() };
    render();
  };
  L.prioSet = x => { const p = Object.assign({}, prCur(), x); return prioPost(p, 'Политика сохранена — нода перечитала её'); };
  L.toPrio = id => { S.prio = id; S.tab.prio = 'lists'; S.prioEdit = null; };
  L.prioPick = id => { S.prio = id; S.prioEdit = null; render(); };
  L.pdUse = (n, on) => { const use = prUse(prCur()).filter(x => x !== n); if (on) use.push(n); prioTouch(use); };
  L.pdDrag = n => { dragCh = n; };
  L.pdDrop = n => {
    const use = prUse(prCur()).slice(), from = use.indexOf(dragCh), to = use.indexOf(n);
    dragCh = null;
    if (from < 0 || to < 0 || from === to) return;
    use.splice(to, 0, use.splice(from, 1)[0]);
    prioTouch(use);
  };
  L.prioSave = once(async () => {
    const p = prCur();
    if (!prioDirty(p)) return;
    try {
      L.ch = await api('POST', '/api/channels/prio', Object.assign({}, p, { use: S.prioDraft.use }));
      S.prioDraft = null;
      toast('Политика сохранена — нода перечитала её');
    } catch (e) { toast(e.message); }
    render();
  });
  L.prioCancel = () => { S.prioDraft = null; render(); };
  L.prioRename = () => { const p = prCur(); S.prioEdit = null; prioPost(Object.assign({}, p, { title: $('#pe1').value.trim(), multi: $('#pe2').checked }), 'Политика сохранена'); };
  L.prioLim = n => {
    if (isNative(n)) return;
    const p = prCur(), l = (p.limits || {})[n] || {};
    const sel = (id, v, lab) => `<div class="fld"><label for="${id}">${lab}</label><select id="${id}"><option value="0">Отключено</option>${[1, 5, 10, 20, 50, 100, 200, 500].concat(v && ![1, 5, 10, 20, 50, 100, 200, 500].includes(v) ? [v] : []).map(x => `<option value="${x}" ${v === x ? 'selected' : ''}>${x} Мбит/с</option>`).join('')}</select></div>`;
    dialog('Ограничение скорости', `Для подключения «${esc(tt(chOf(n)))}» в политике «${esc(p.title)}». Делится на всех, кто выходит по этой политике.`,
      sel('pl1', l.in || 0, 'Входящий трафик (к участникам)') + sel('pl2', l.out || 0, 'Исходящий трафик (от участников)'),
      `<button class="btn pri" type="button" onclick="LIVE.prioLimSave('${esc(n)}')">Сохранить</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>`);
  };
  L.prioLimSave = n => { const limits = Object.assign({}, prCur().limits || {}); limits[n] = { in: +$('#pl1').value, out: +$('#pl2').value }; L.prioSet({ limits }); };
  L.prioNew = () => {
    const P = L.ch.prios || [];
    dialog('Новая политика', 'Порядок каналов можно скопировать из другой политики и поправить.',
      `<div class="fld"><label for="pr1">Название</label><input id="pr1" placeholder="Например, Офис" maxlength="40"></div>
       <div class="fld"><label for="pr3">Начать с</label><select id="pr3"><option value="">Пустой политики</option>${P.map(x => `<option value="${esc(x.id)}">Копии «${esc(x.title)}»</option>`).join('')}</select></div>
       <label class="chk"><input id="pr4" type="checkbox">Многопутевая передача</label>`,
      `<button class="btn pri" type="button" onclick="LIVE.prioAdd()">Добавить</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>`);
  };
  L.prioAdd = async () => {
    const src = (L.ch.prios || []).find(p => p.id === $('#pr3').value);
    const body = { id: '', title: $('#pr1').value.trim(), use: src ? src.use : [], last: src ? src.last : 'direct', multi: $('#pr4').checked, auto: src ? !!src.auto : false, limits: src ? src.limits : undefined };
    if (await prioPost(body, 'Политика добавлена')) { S.prio = ownPrios().slice(-1)[0].id; render(); }
  };
  L.prioAskDel = () => { const p = prCur(); dialog(`Удалить политику «${esc(p.title)}»?`, 'Подключения останутся, удалится только порядок.', '', `<button class="btn danger" type="button" onclick="LIVE.prioDel()">Удалить</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>`); };
  L.prioDel = async () => {
    const p = prCur();
    closeDlg();
    try { L.ch = await api('POST', '/api/channels/prio/delete', { name: p.id }); S.prio = 'default'; if (S.prioDraft && S.prioDraft.id === p.id) S.prioDraft = null; toast('Политика удалена'); } catch (e) { toast(e.message); }
    render();
  };

  // Consumers: member, tag and segment chips dragged onto a policy.
  // Each chip sits under the policy its own rule names; a member with no rule
  // of its own, of its tags or of its segment is shown under the default.
  function prioUse() {
    const own = L.can('network'), R = L.ch.rules.rules;
    const mems = [...new Set(NETS.flatMap(n => n.members.map(m => m.id)))], tags = [...new Set(NETS.flatMap(n => n.members.flatMap(m => m.tags || [])))], segs = segsOf();
    const ruleOf = (m, v) => (R.find(r => r.match === m && r.value === v) || {}).via;
    const tagsOf = id => NETS.flatMap(n => n.members.filter(m => m.id === id).flatMap(m => m.tags || []));
    const vlanOf = id => primaryOf(NETS.flatMap(n => n.members).find(m => m.id === id) || {});
    const leftover = m => !ruleOf('member', m) && !tagsOf(m).some(t => ruleOf('tag', t)) && !ruleOf('vlan', String(vlanOf(m)));
    const memIn = id => mems.filter(m => id === 'default' ? leftover(m) || ruleOf('member', m) === 'default' : ruleOf('member', m) === id);
    const tagIn = id => tags.filter(t => id === 'default' ? !ruleOf('tag', t) || ruleOf('tag', t) === 'default' : ruleOf('tag', t) === id);
    const segIn = id => segs.filter(s => { const v = ruleOf('vlan', String(s.id)); return id === 'default' ? !v || v === 'default' : v === id; });
    const count = id => memIn(id).length + tagIn(id).length + segIn(id).length;
    const chip = (kind, v, label) => {
      const tag = own ? 'button' : 'span';
      const attrs = own ? `type="button" draggable="true" data-value="${esc(v)}" ondragstart="LIVE.chipDrag('${kind}',this.dataset.value)" onclick="LIVE.choosePolicy('${kind}',this.dataset.value)"` : '';
      return `<${tag} class="m-chip ${kind === 'tag' ? 'tag' : kind === 'vlan' ? 'seg' : ''}" ${attrs}>${own ? DRAG : ''}${kind === 'tag' ? '# ' : ''}${esc(label || v)}</${tag}>`;
    };
    const m = memIn(S.prio), t = tagIn(S.prio), g = segIn(S.prio);
    return `<div class="pl-wrap use"><div class="pl-head"><span>Политика</span><span>Кто выходит по ней</span></div>
      ${prioSide(own, count, true)}
      <div class="pl-main" style="padding:16px 20px">
       <div class="pl-sec">Участники сети</div><div class="m-chips">${m.length ? m.map(x => chip('member', x)).join('') : '<span class="mute">—</span>'}</div>
       <div class="pl-sec">Теги</div><div class="m-chips">${t.length ? t.map(x => chip('tag', x)).join('') : '<span class="mute">—</span>'}</div>
       <div class="pl-sec">Сегменты</div><div class="m-chips">${g.length ? g.map(s => chip('vlan', String(s.id), s.name)).join('') : '<span class="mute">—</span>'}</div>
       <p class="hint">Нажмите на плашку или перетащите её на политику слева. Правило участника важнее правила тега, тег важнее сегмента. Списки адресов (по сайтам) — во «Внешних каналах» → «Правила выхода».</p>
      </div></div>`;
  }
  L.choosePolicy = (kind, v) => {
    const options = [['default', 'Политика по умолчанию'], ['direct', 'Напрямую'], ['block', 'Без доступа в интернет'],
      ...ownPrios().map(p => [p.id, p.title])];
    dialog('Назначить политику', esc(v),
      `<div class="fld"><label for="policyChoice">Политика</label><select id="policyChoice">${options.map(([id, title]) =>
        `<option value="${esc(id)}" ${id === S.prio ? 'selected' : ''}>${esc(title)}</option>`).join('')}</select></div>`,
      `<button type="button" class="btn pri" id="policySave">Сохранить</button><button type="button" class="btn" onclick="closeDlg()">Отмена</button>`);
    $('#policyChoice').focus();
    $('#policySave').onclick = () => {
      const target = $('#policyChoice').value;
      closeDlg();
      if (target === S.prio) return;
      L.chipDrag(kind, v); L.chipDrop(target);
    };
  };
  L.chipDrag = (kind, v) => { dragChip = [kind, v]; };
  // Drop on default clears the rule; drop on a policy or «no access» writes via.
  // The new rule is put where it keeps precedence right: member rules go
  // first, tag rules before segment and address-list rules, segment rules
  // before address-list rules (the first matching rule wins).
  L.chipDrop = id => {
    if (!dragChip) return;
    const [kind, v] = dragChip;
    dragChip = null;
    const R = L.ch.rules.rules.filter(r => !(r.match === kind && r.value === v));
    if (id && id !== 'default') {
      const r = { match: kind, value: v, via: id };
      if (kind === 'member') R.unshift(r);
      else {
        const after = kind === 'tag' ? x => x.match === 'list' || x.match === 'vlan' : x => x.match === 'list';
        const k = R.findIndex(after);
        R.splice(k < 0 ? R.length : k, 0, r);
      }
    }
    saveRules(R);
  };

  // The "Adapters" page: the link check of the server's own adapter (the
  // "direct" connection), then its addresses and routes.
  function addrsPage() {
    if (!L.net) { loadNet().then(() => { if (S.route === 'adapters' || S.route === 'addrs') render(); }); return pageHead('Адаптеры', '') + '<p class="mute">Загружаю…</p>'; }
    if (!L.ch) loadChannels().then(() => { if (S.route === 'adapters' || S.route === 'addrs') render(); });
    const k = (L.ch && L.ch.direct_check) || { kind: 'off', every: 10, fails: 5, probe: '' };
    const st = ((L.ch && (L.ch.status || []).find(s => s.name === 'direct')) || {}).state || (k.kind && k.kind !== 'off' ? 'up' : '');
    return pageHead('Адаптеры', 'Сетевые адаптеры сервера, их адреса и маршруты. Сети loft — в Сегментах, туннели — во Внешних каналах.') + pingCheckBox(k, st, true, L.can('network')) + netAddrLive();
  }
  // The mock's ping-check box (pingCheckBox) asks pcSaved for the stored
  // settings and calls pcSave / pcCancel; here they are the link check of the
  // server's own adapter, stored on the server (/api/channels/direct-check).
  window.pcSaved = () => {
    const k = (L.ch && L.ch.direct_check) || { kind: 'off', every: 10, fails: 5, probe: '' };
    return { kind: k.kind || 'off', probe: k.probe || '', every: k.every || 10, fails: k.fails || 5 };
  };
  L.pcSave = async () => {
    if (!pcValid()) { pcTick(); return; }
    const a = pcNow();
    const body = a.kind === 'off' ? {} : a;
    try { L.ch = await api('POST', '/api/channels/direct-check', body); toast('Проверка сохранена — нода перечитала её'); } catch (e) { toast(e.message); }
    render();
  };
  window.pcSave = L.pcSave;
  window.pcCancel = () => render();
  function channelsPage() {
    if (!L.ch) { loadChannels().then(() => { if (S.route === 'channels') render(); }); return pageHead('Внешние каналы', '') + '<p class="mute">Загружаю…</p>'; }
    return pageHead('Внешние каналы', 'VPN-каналы и прокси для выхода в интернет и приёма. SSTP и прокси встроены в loft, остальные — пакетами.') + channelsView();
  }
  function networkView() { return channelsPage(); }

  /* ── panel users: accounts, roles, sessions, log ── */
  // Panel users are people who administer this panel, not network members.
  // A role gives each area (AREA_RU keys) a level: 0 none, 1 view, 2 change.
  // The server checks the same levels on every request; the page only hides
  // what the role cannot use.
  L.us = null; L.sess = null; L.log = null;
  const AREA_RU = { main: 'Обзор', node: 'Нода loft', members: 'Участники сети', segments: 'Сегменты сети', network: 'Интернет', domains: 'Домены', mail: 'Почта', packages: 'Пакеты', users: 'Пользователи', system: 'Система', settings: 'Настройки' };
  const ROLE_RU = { owner: 'Владелец', operator: 'Оператор', viewer: 'Наблюдатель' };
  const roleName = r => (r && (r.builtin || r.id === 'owner') ? ROLE_RU[r.id] : r && r.name) || '—';
  const roleOf = id => ((L.us && L.us.roles) || []).find(r => r.id === id);
  // L.can(area) - may change; L.can(area, 1) - may at least view.
  L.can = (a, l = 2) => a === 'forward' ? L.me?.role === 'owner' : !!(L.me && L.me.perms && L.me.perms[a] >= l);
  // Go's zero time ("0001-01-01...") means "never".
  const when2 = v => v && !String(v).startsWith('0001') ? new Date(v).toLocaleString(LOC(), { dateStyle: 'short', timeStyle: 'short' }) : '—';
  const agoT = v => { if (!v || String(v).startsWith('0001')) return '—'; const s = (Date.now() - new Date(v)) / 1000; return s < 90 ? 'сейчас' : s < 3600 ? Math.round(s / 60) + ' мин назад' : s < 86400 ? Math.round(s / 3600) + ' ч назад' : Math.round(s / 86400) + ' дн. назад'; };
  const device = ua => { ua = ua || ''; const b = /Edg\//.test(ua) ? 'Edge' : /Firefox\//.test(ua) ? 'Firefox' : /Chrome\//.test(ua) ? 'Chrome' : /Safari\//.test(ua) ? 'Safari' : /curl\//.test(ua) ? 'curl' : ua.split(/[ /]/)[0] || '—'; const o = /iPhone|iPad/.test(ua) ? 'iOS' : /Android/.test(ua) ? 'Android' : /Mac OS X/.test(ua) ? 'macOS' : /Windows/.test(ua) ? 'Windows' : /Linux/.test(ua) ? 'Linux' : ''; return o ? `${b} · ${o}` : b; };
  // Users and roles (/api/users), plus what the open tab needs: sessions and
  // API tokens (/api/sessions) or the change log (/api/audit).
  function loadUsers() { return readPage('users', async () => {
    const t = S.tab.users;
    L.us = await api('GET', '/api/users');
    if (t === 'sess') L.sess = await api('GET', '/api/sessions') || [];
    if (t === 'log') L.log = await api('GET', '/api/audit') || [];
  }); }
  L.usersTab = t => { S.tab.users = t; L.sess = L.log = null; render(); };
  function usersView() {
    if (!L.can('users', 1)) return pageHead('Пользователи панели', '') + `<div class="empty"><div class="empty-ic">${ic('i-gear', 28)}</div><b>Нет доступа</b><p>Вашей роли этот раздел не виден.</p></div>`;
    const t = S.tab.users;
    if (readErrors.has('users') || !L.us || (t === 'sess' && !L.sess) || (t === 'log' && !L.log)) return pendingPage('users', 'Пользователи панели', loadUsers);
    const own = L.can('users');
    let body;
    if (t === 'roles') {
      const n = id => L.us.users.filter(u => u.role === id).length;
      const sum = r => { const ch = Object.keys(AREA_RU).filter(a => r.perms[a] === 2), vw = Object.keys(AREA_RU).filter(a => r.perms[a] === 1); return r.id === 'owner' ? 'всё, включая пользователей, пакеты и обновления' : [ch.length ? 'менять: ' + ch.map(a => AREA_RU[a]).join(', ') : '', vw.length ? 'смотреть: ' + vw.map(a => AREA_RU[a]).join(', ') : ''].filter(Boolean).join('; ') || 'ничего'; };
      body = blk('Роли', 'Роль задаёт, какие разделы пользователь видит и что может менять.', (own ? `<div class="acts"><button class="btn" type="button" onclick="LIVE.openRole('')">${ic('i-plus')}Добавить роль</button></div>` : '') +
        table(['Роль', 'Что может', 'Пользователей'], L.us.roles.map(r => `<tr class="click" onclick="LIVE.openRole('${r.id}')"><td><b>${esc(roleName(r))}</b></td><td style="white-space:normal;min-width:260px">${esc(sum(r))}</td><td class="num">${n(r.id)}</td></tr>`).join('')));
    } else if (t === 'sess') {
      const rows = L.sess.sessions.sort((a, b) => new Date(b.seen) - new Date(a.seen)).map(x => `<tr><td><b>${esc(x.user)}</b>${x.me ? ' <span class="mute">(это вы)</span>' : ''}</td><td class="mono">${esc(x.ip)}</td><td>${esc(device(x.agent))}</td><td>${when2(x.created)}</td><td>${agoT(x.seen)}</td><td class="r">${x.me || !own ? '' : `<button class="btn sm" type="button" onclick="LIVE.endSess('${x.key}')">Завершить</button>`}</td></tr>`).join('') +
        (L.sess.tokens || []).map(x => `<tr><td><b>${esc(x.user)}</b></td><td class="mono">API-токен</td><td class="mono mute">lpt_…${esc(x.tail)}</td><td>${when2(x.issued)}</td><td>${agoT(x.used)}</td><td class="r">${own ? `<button class="btn sm" type="button" onclick="LIVE.tokRevoke('${esc(x.user)}')">Отозвать</button>` : ''}</td></tr>`).join('');
      body = blk('Сессии', 'Кто сейчас вошёл в панель.', table(['Пользователь', 'Откуда', 'Устройство', 'Вход', 'Активность', { t: '', r: 1 }], rows));
    } else if (t === 'log') {
      const who = L.logWho || '';
      const list = L.log.filter(x => !who || x.user === who);
      body = blk('Журнал', 'Все изменения, сделанные через панель и API.', `<div class="acts"><div class="fld" style="margin:0;min-width:min(240px,100%)"><label for="lg1">Кто</label><select id="lg1" onchange="LIVE.logWho=this.value;render()"><option value="">Все</option>${[...new Set(L.log.map(x => x.user))].map(u => `<option value="${esc(u)}" ${u === who ? 'selected' : ''}>${esc(whoText(u))}</option>`).join('')}</select></div></div>` +
        table(['Когда', 'Кто', 'Действие', 'Откуда'], list.map(x => `<tr><td class="num">${when2(x.at)}</td><td><b>${esc(whoText(x.user))}</b></td><td>${esc(opText(x))}</td><td class="mono mute">${x.from === 'token' ? 'API-токен' : esc(x.from || '—')}</td></tr>`).join('') || `<tr><td colspan="4" class="mute">Записей нет.</td></tr>`));
    } else {
      const st = u => u.invited ? pill('приглашён · до ' + when2(u.invite_until), 'busy') : u.disabled ? pill('выключен') : pill('может входить', 'ok');
      body = blk('Пользователи', '', (own ? `<div class="acts"><button class="btn pri" type="button" onclick="LIVE.openUser('')">${ic('i-plus')}Добавить пользователя</button></div>` : '') +
        table(['Логин', 'Роль', 'API-токен', 'Был', 'Состояние'], L.us.users.map(u => `<tr class="click" onclick="LIVE.openUser('${u.login}')"><td><b>${esc(u.login)}</b><span class="sub">${esc(u.name || '')}</span></td><td>${esc(roleName(roleOf(u.role)).toLowerCase())}</td><td class="mono mute">${u.token_tail ? 'lpt_…' + esc(u.token_tail) : 'нет'}</td><td>${agoT(u.seen)}</td><td>${st(u)}</td></tr>`).join('')));
    }
    return pageHead('Пользователи панели', 'Кто входит в эту панель. Это не участники сети: у участника сети свой ключ и профиль подключения.') +
      `<div class="tabs" role="tablist">${[['list', 'Пользователи'], ['roles', 'Роли'], ['sess', 'Сессии'], ['log', 'Журнал']].map(([k, tt]) => `<button class="tab ${t === k ? 'on' : ''}" role="tab" aria-selected="${t === k}" type="button" onclick="LIVE.usersTab('${k}')">${tt}</button>`).join('')}</div>` + body;
  }
  // what a log entry says: the route and its target
  // (the server logs each write as "METHOD /path" plus a target; jobs the
  // server starts by itself are logged as "system <event>")
  const OPS = {
    'POST /api/login': 'Вошёл в панель', 'POST /api/logout': 'Вышел', 'POST /api/invite': 'Принял приглашение и задал пароль', 'POST /api/setup': 'Создал владельца',
    'POST /api/network/apply': 'Применил сеть loft', 'POST /api/members/key': 'Выдал ключ участнику', 'POST /api/members/proto': 'Изменил протоколы участника', 'POST /api/wizard/member': 'Создал участника сети', 'POST /api/node/restart': 'Перезапустил ноду loft',
    'POST /api/domain': 'Сменил имена сервера', 'POST /api/cert/issue': 'Выпустил сертификаты', 'POST /api/wizard/done': 'Закончил мастер установки',
    'POST /api/packages/apply': 'Запустил задание с пакетами', 'POST /api/packages/unit': 'Включил или выключил пакет', 'POST /api/update/settings': 'Изменил настройки обновлений', 'POST /api/update/check': 'Проверил обновления', 'POST /api/update/apply': 'Запустил обновление',
    'POST /api/net/change': 'Изменил адрес или маршрут', 'POST /api/net/confirm': 'Подтвердил изменение сети', 'POST /api/net/revert': 'Откатил изменение сети',
    'POST /api/channels/save': 'Сохранил канал', 'POST /api/channels/delete': 'Удалил канал', 'POST /api/channels/switch': 'Включил или выключил канал', 'POST /api/channels/rules': 'Изменил правила выхода', 'POST /api/channels/wgkey': 'Создал пару ключей WireGuard',
    'POST /api/settings/panel': 'Изменил настройки панели', 'POST /api/settings/qr': 'Изменил логотип QR-кодов Loft', 'POST /api/settings/timezone': 'Сменил часовой пояс сервера', 'POST /api/settings/notify': 'Изменил уведомления', 'POST /api/settings/notify/test': 'Отправил пробное письмо',
    'POST /api/channels/prio': 'Сохранил список приоритетов', 'POST /api/channels/prio/delete': 'Удалил список приоритетов', 'POST /api/channels/direct-check': 'Изменил проверку доступности интернета',
    'POST /api/domains/zone': 'Изменил зону', 'POST /api/domains/record': 'Изменил DNS-запись', 'POST /api/domains/provider': 'Изменил DNS-провайдера', 'POST /api/domains/cert': 'Выпустил сертификат', 'POST /api/domains/cert/upload': 'Загрузил сертификат', 'POST /api/domains/cert/delete': 'Удалил сертификат',
    'POST /api/mail/domain': 'Изменил почтовый домен', 'POST /api/mail/box': 'Изменил ящик', 'POST /api/mail/alias': 'Изменил псевдоним', 'POST /api/mail/helo': 'Изменил имя HELO', 'POST /api/mail/webmail': 'Открыл веб-почту', 'POST /api/mail/apply': 'Применил настройки почты', 'POST /api/mail/dns': 'Создал записи почты в DNS', 'POST /api/mail/cert': 'Выпустил сертификат почты',
    'POST /api/nodecfg': 'Изменил настройки ноды', 'POST /api/nodecfg/lists': 'Изменил списки ноды', 'POST /api/nodecfg/token': 'Сменил токен ноды', 'POST /api/packages/mtproto': 'Изменил MTProto-прокси',
    'POST /api/system/guard': 'Изменил защиту', 'POST /api/system/guard/ban': 'Заблокировал адрес', 'POST /api/system/guard/unban': 'Разблокировал адрес', 'POST /api/system/user': 'Изменил учётную запись Linux', 'POST /api/system/user/delete': 'Удалил учётную запись Linux',
    'POST /api/system/backup/run': 'Сделал резервную копию', 'POST /api/system/backup/settings': 'Изменил расписание копий', 'POST /api/system/backup/store': 'Изменил хранилище копий', 'POST /api/system/backup/phrase': 'Создал фразу восстановления', 'POST /api/system/backup/restore': 'Восстановил из копии', 'POST /api/system/backup/fetch': 'Скачал копию из хранилища', 'POST /api/system/backup/upload': 'Загрузил копию',
    'POST /api/me/password': 'Сменил свой пароль', 'POST /api/me/token': 'Выпустил или отозвал свой API-токен', 'POST /api/me/sessions/end': 'Завершил свою сессию',
    'system cert-pending': 'Ожидает выдачи сертификата', 'system subdomain-active': 'Переключил ноду на поддомен', 'system cert': 'Продлил сертификат', 'system cert-failed': 'Не смог продлить сертификат', 'system dns-ips': 'Обновил DNS-записи на новые адреса сервера', 'system backup': 'Начал резервную копию по расписанию', 'system update': 'Начал автообновление до', 'system login-block': 'Заблокировал вход после неудачных попыток с',
    'POST /api/users/save': 'Сохранил пользователя', 'POST /api/users/delete': 'Удалил пользователя', 'POST /api/users/token': 'Выпустил или отозвал API-токен', 'POST /api/roles/save': 'Сохранил роль', 'POST /api/roles/delete': 'Удалил роль', 'POST /api/sessions/end': 'Завершил сессию',
  };
  const opText = x => (OPS[x.op] || x.op) + (x.target ? ' ' + x.target : '');
  const whoText = u => u === 'system' ? 'система' : u;

  /* ── #me: own profile, password, API token, sessions ── */
  // Every signed-in user may manage their own account here, whatever their
  // role: /api/me and /api/me/* act on the caller only.
  L.my = null;
  const RIGHT = ['нет', 'смотрит', 'меняет'];
  function meView() {
    if (!L.my) { api('GET', '/api/me').then(r => { L.my = r; if (S.route === 'me') render(); }, e => toast(e.message)); return pageHead('Личный кабинет', '') + '<p class="mute">Загружаю…</p>'; }
    const M = L.my, me = M.me, tk = M.token;
    return pageHead('Личный кабинет', 'Ваш вход в панель: права роли, пароль, API-токен и сессии.') +
      blk('Профиль', '', `<dl class="kv"><div><dt>Логин</dt><dd class="mono">${esc(me.login)}</dd></div>${me.name ? `<div><dt>Имя</dt><dd>${esc(me.name)}</dd></div>` : ''}<div><dt>Роль</dt><dd>${esc(ROLE_RU[me.role] || me.role_name || me.role)}</dd></div><div><dt>Последний вход</dt><dd>${agoT(M.seen)}</dd></div></dl>
        <details class="adv" style="margin-top:12px"><summary>Права роли</summary>${table(['Раздел', 'Доступ'], Object.keys(AREA_RU).map(a => `<tr><td>${AREA_RU[a]}</td><td>${RIGHT[me.perms[a] || 0]}</td></tr>`).join(''))}</details>`) +
      blk('Пароль', 'После смены остальные ваши сессии завершатся.', `<button class="btn" type="button" onclick="LIVE.openMyPw()">Сменить пароль</button>`) +
      blk('API-токен', 'Для скриптов и интеграций: заголовок Authorization: Bearer …. Права — как у вашей роли.', tk
        ? `<div class="uri" style="margin-bottom:16px">lpt_…${esc(tk.tail)} · выпущен ${when2(tk.issued)} · последний раз ${agoT(tk.used)}</div><div class="acts"><button class="btn" type="button" onclick="LIVE.myTok(false)">Перевыпустить</button><button class="btn danger" type="button" onclick="LIVE.myTok(true)">Отозвать</button></div>`
        : `<p class="hint" style="margin:0 0 16px">Токена нет.</p><button class="btn" type="button" onclick="LIVE.myTok(false)">Выпустить токен</button>`) +
      blk('Сессии', 'Где вы сейчас вошли в панель.', `<div class="acts">${M.sessions.length > 1 ? `<button class="btn" type="button" onclick="LIVE.myEnd('')">Завершить остальные</button>` : ''}<button class="btn" type="button" onclick="goOut()">${ic('i-out', 18)}Выйти</button></div>` +
        table(['Устройство', 'IP', 'Вход', 'Активность', { t: '', r: 1 }], M.sessions.sort((a, b) => new Date(b.seen) - new Date(a.seen)).map(x => `<tr><td>${esc(device(x.agent))}${x.me ? ' <span class="mute">(это устройство)</span>' : ''}</td><td class="mono">${esc(x.ip)}</td><td>${when2(x.created)}</td><td>${agoT(x.seen)}</td><td class="r">${x.me ? '' : `<button class="btn sm" type="button" onclick="LIVE.myEnd('${esc(x.key)}')">Завершить</button>`}</td></tr>`).join('') || `<tr><td colspan="5" class="mute">Вход по API-токену: сессий нет.</td></tr>`));
  }
  const reMe = async () => { try { L.my = await api('GET', '/api/me'); } catch (e) { /* 401 goes to sign-in */ } render(); };
  L.openMyPw = () => dialog('Сменить пароль', 'Остальные ваши сессии завершатся.', `
      <div class="fld"><label for="me1">Текущий пароль</label><input id="me1" type="password" autocomplete="current-password"></div>
      <div><div class="fld"><label for="me2">Новый пароль</label><input id="me2" type="password" autocomplete="new-password" data-pw-min="9"></div><div class="hint" data-pw-hint>Не короче 9 знаков.</div></div>`,
    `<button class="btn pri" type="button" onclick="LIVE.myPw()">Сменить</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>`);
  L.myPw = once(async () => {
    if (!pwCheck($('#dlgRoot'), true)) { toast('Проверьте пароль'); return; }
    try { await api('POST', '/api/me/password', { current: $('#me1').value, password: $('#me2').value }); closeDlg(); toast('Пароль изменён'); await reMe(); } catch (e) { toast(e.message); }
  });
  L.myTok = once(async revoke => {
    try {
      const r = await api('POST', '/api/me/token', { revoke });
      await reMe();
      if (revoke) toast('Токен отозван');
      else dialog('Ваш API-токен', 'Показан один раз. Передавайте в заголовке Authorization: Bearer ….', `<div class="uri" id="tokv">${esc(r.token)}</div><div class="acts" style="margin:0"><button class="btn sm pri" type="button" onclick="LIVE.copy('#tokv')">Копировать токен</button></div>`, `<button class="btn pri" type="button" onclick="closeDlg()">Готово</button>`);
    } catch (e) { toast(e.message); }
  });
  L.myEnd = once(async key => {
    try { await api('POST', '/api/me/sessions/end', key ? { key } : { others: true }); toast(key ? 'Сессия завершена' : 'Остальные сессии завершены'); } catch (e) { toast(e.message); }
    await reMe();
  });
  // The user dialog (new when login is ''). The last enabled owner keeps the
  // owner role, and nobody can switch off or delete themselves: the server
  // refuses both, so the dialog does not offer them.
  L.openUser = login => {
    const nw = !login, u = nw ? { login: '', name: '', role: 'viewer' } : L.us.users.find(x => x.login === login), own = L.can('users');
    const owners = L.us.users.filter(x => x.role === 'owner' && !x.disabled).length, lastOwner = u.role === 'owner' && owners < 2;
    const ro = own ? '' : 'disabled';
    dialog(nw ? 'Новый пользователь' : esc(u.login), nw ? 'Пароль задаёт сам пользователь по ссылке-приглашению или вы — здесь.' : lastOwner ? 'Владелец: роль не меняется, пока он единственный.' : '', `
      <div class="fld"><label for="pu1">Логин</label><input id="pu1" class="mono" value="${esc(u.login)}" ${nw ? '' : 'readonly'} placeholder="bob"></div>
      <div class="fld"><label for="pu2">Имя</label><input id="pu2" value="${esc(u.name || '')}" ${ro}></div>
      <div class="fld"><label for="pu3">Роль</label><select id="pu3" ${lastOwner || !own ? 'disabled' : ''}>${L.us.roles.map(r => `<option value="${r.id}" ${r.id === u.role ? 'selected' : ''}>${esc(roleName(r))}</option>`).join('')}</select></div>
      ${own ? `<div><div class="fld"><label for="pu4">Пароль</label><input id="pu4" type="password" autocomplete="new-password" placeholder="${nw ? '' : 'не менять'}" data-pw-min="9" ${nw ? '' : 'data-pw-optional'}></div>${nw ? `<button class="btn sm" type="button" style="margin-top:10px" onclick="LIVE.userSave(true)">Ссылка-приглашение на 24 часа</button>` : u.invited ? '<div class="hint">Приглашение ещё не принято. Пароль здесь заменит его.</div>' : ''}</div>` : ''}
      ${nw ? '' : `<div class="dlg-sec">API-токен</div>
      ${!u.token_tail ? `<p class="hint" style="margin:0">Нет токена. Токен даёт те же права, что роль, для скриптов и интеграций.</p>${own ? `<button class="btn sm" type="button" style="align-self:flex-start" onclick="LIVE.tokIssue('${esc(u.login)}')">Выпустить токен</button>` : ''}`
        : `<div class="uri">lpt_…${esc(u.token_tail)} · выпущен ${when2(u.token_issued)} · последний раз ${agoT(u.token_used)}</div>${own ? `<div class="acts" style="margin:0"><button class="btn sm" type="button" onclick="LIVE.tokIssue('${esc(u.login)}')">Перевыпустить</button><button class="btn sm danger" type="button" onclick="LIVE.tokRevoke('${esc(u.login)}')">Отозвать</button></div>` : ''}`}
      ${lastOwner || u.login === L.me.login ? '' : `<label class="chk"><input id="pu5" type="checkbox" ${u.disabled ? '' : 'checked'} ${ro}>Может входить</label>`}`}`,
      own ? `<button class="btn pri" type="button" onclick="LIVE.userSave(false)">${nw ? 'Создать' : 'Сохранить'}</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>${nw || lastOwner || u.login === L.me.login ? '' : `<button class="icb del" type="button" aria-label="Удалить пользователя" style="margin-left:auto" onclick="LIVE.userDel('${esc(u.login)}')">${ic('i-trash')}</button>`}`
        : `<button class="btn" type="button" onclick="closeDlg()">Закрыть</button>`);
    L.edUser = { nw, login: u.login };
  };
  // Save a user (/api/users/save). With invite, no password is sent: the
  // server answers with an invitation path, valid 24 hours and once, and
  // the user sets the password on the #invite page.
  L.userSave = async invite => {
    const nw = L.edUser.nw, pw = $('#pu4').value;
    if (!invite && (nw || pw) && !pwCheck($('#dlgRoot'), !nw)) { toast('Проверьте пароль'); return; }
    if (nw && !invite && !pw) { toast('Задайте пароль или сделайте ссылку-приглашение'); return; }
    const body = { new: nw, login: nw ? $('#pu1').value.trim() : L.edUser.login, name: $('#pu2').value.trim(), role: $('#pu3').value, password: invite ? '' : pw, invite: !!invite, disabled: $('#pu5') ? !$('#pu5').checked : false };
    try {
      const r = await api('POST', '/api/users/save', body);
      await loadUsers(); render();
      if (r.invite) {
        const link = location.origin + '/' + r.invite;
        dialog('Приглашение для ' + esc(body.login), 'Ссылка действует 24 часа и открывается один раз. Передайте её пользователю — пароль он задаст сам.',
          `<div class="uri" id="invl">${esc(link)}</div><div class="acts" style="margin:0"><button class="btn sm pri" type="button" onclick="LIVE.copy('#invl')">Копировать ссылку</button></div>`, `<button class="btn pri" type="button" onclick="closeDlg()">Готово</button>`);
      } else { closeDlg(); toast('Сохранено'); }
    } catch (e) { toast(e.message); }
  };
  L.userDel = login => dialog(`Удалить пользователя «${esc(login)}»?`, 'Его сессии и API-токен перестанут действовать.', '', `<button class="btn danger" type="button" onclick="LIVE.userDelGo('${esc(login)}')">Удалить</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>`);
  L.userDelGo = async login => { closeDlg(); try { await api('POST', '/api/users/delete', { login }); toast('Пользователь удалён'); } catch (e) { toast(e.message); } await loadUsers(); render(); };
  // A new API token (lpt_...) is shown once; afterwards only its tail is known.
  L.tokIssue = async login => {
    try {
      const r = await api('POST', '/api/users/token', { login });
      await loadUsers(); render();
      dialog('API-токен ' + esc(login), 'Показан один раз. Передавайте в заголовке Authorization: Bearer ….', `<div class="uri" id="tokv">${esc(r.token)}</div><div class="acts" style="margin:0"><button class="btn sm pri" type="button" onclick="LIVE.copy('#tokv')">Копировать токен</button></div>`, `<button class="btn pri" type="button" onclick="closeDlg()">Готово</button>`);
    } catch (e) { toast(e.message); }
  };
  L.tokRevoke = async login => { closeDlg(); try { await api('POST', '/api/users/token', { login, revoke: true }); toast('Токен отозван'); } catch (e) { toast(e.message); } L.sess = null; await loadUsers(); render(); };
  L.endSess = async key => { try { await api('POST', '/api/sessions/end', { key }); toast('Сессия завершена'); } catch (e) { toast(e.message); } L.sess = null; await loadUsers(); render(); };
  L.openRole = id => {
    const nw = !id, r = nw ? { id: '', name: '', perms: {} } : roleOf(id), fixed = id === 'owner' || !L.can('users');
    dialog(nw ? 'Новая роль' : 'Роль «' + esc(roleName(r)) + '»', id === 'owner' ? 'У владельца все права, их не изменить.' : 'Что видно в меню и что можно менять.', `
      ${nw ? '<div class="fld"><label for="ro1">Название</label><input id="ro1"></div>' : ''}
      <div class="tw" style="border:1px solid var(--line)"><table class="t"><thead><tr><th scope="col">Раздел</th>${['нет', 'смотреть', 'менять'].map(x => `<th scope="col" class="c">${x}</th>`).join('')}</tr></thead><tbody>
      ${Object.keys(AREA_RU).map(a => `<tr><td>${AREA_RU[a]}</td>${[0, 1, 2].map(v => `<td class="c"><input type="radio" name="pa-${a}" value="${v}" aria-label="${AREA_RU[a]}: ${['нет', 'смотреть', 'менять'][v]}" ${(r.perms[a] || 0) === v ? 'checked' : ''} ${fixed ? 'disabled' : ''} style="width:18px;height:18px;accent-color:var(--ink)"></td>`).join('')}</tr>`).join('')}</tbody></table></div>
      <p class="hint" style="margin:0">Раздел без права «смотреть» пропадает из меню. Пароли, ключи и токены видны только тем, кто может «менять».</p>`,
      fixed ? `<button class="btn" type="button" onclick="closeDlg()">Закрыть</button>` : `<button class="btn pri" type="button" onclick="LIVE.roleSave('${r.id}')">${nw ? 'Создать' : 'Сохранить'}</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>${nw || r.builtin ? '' : `<button class="icb del" type="button" aria-label="Удалить роль" style="margin-left:auto" onclick="LIVE.roleDel('${r.id}')">${ic('i-trash')}</button>`}`);
  };
  L.roleSave = async id => {
    const perms = {};
    Object.keys(AREA_RU).forEach(a => { const c = document.querySelector(`input[name="pa-${a}"]:checked`); perms[a] = c ? +c.value : 0; });
    try { await api('POST', '/api/roles/save', { id, name: id ? '' : $('#ro1').value.trim(), perms }); closeDlg(); toast('Роль сохранена'); } catch (e) { toast(e.message); }
    await loadUsers(); render();
  };
  L.roleDel = async id => { closeDlg(); try { await api('POST', '/api/roles/delete', { id }); toast('Роль удалена'); } catch (e) { toast(e.message); } await loadUsers(); render(); };

  /* invitation page: #invite/TOKEN */
  // Opened without a session. GET /api/invite/TOKEN says whose invitation it
  // is; POST /api/invite sets the password and signs the user in.
  const INV = { login: '', token: '', error: '' };
  function inviteView() {
    return `<div class="fs"><div class="fs-card" style="max-width:420px">${fullHead(esc(location.hostname))}<h1>Приглашение в панель</h1>
      ${INV.error ? `<p class="note-s" style="color:var(--bad)">${esc(INV.error)}</p>` : `<p class="fs-d">Задайте пароль для входа как <b class="mono">${esc(INV.login)}</b>.</p>
      <form class="fs-form" onsubmit="event.preventDefault();LIVE.inviteGo()">
       <div><div class="fld"><label for="iv1">Пароль</label><input id="iv1" type="password" autocomplete="new-password" data-pw-min="9"></div><div class="hint" data-pw-hint>Не короче 9 знаков.</div></div>
       <div><div class="fld"><label for="iv2">Пароль ещё раз</label><input id="iv2" type="password" autocomplete="new-password" data-pw-same="iv1"></div><div class="hint" data-pw-hint></div></div>
       <button class="btn pri" type="submit" style="width:100%">Задать пароль и войти</button></form>`}</div></div>`;
  }
  L.inviteGo = async () => {
    if (!pwCheck($('#full'), true)) { toast('Проверьте пароль'); return; }
    try { const me = await api('POST', '/api/invite', { token: INV.token, password: $('#iv1').value }); history.replaceState(null, '', '#main'); signedIn(me); } catch (e) { toast(e.message); }
  };
  async function startInvite(tok) {
    INV.token = tok;
    try { INV.login = (await api('GET', '/api/invite/' + encodeURIComponent(tok))).login; } catch (e) { INV.error = e.message; }
    S.route = 'invite'; render();
  }

  // the menu shows only what the role may see (and Mail only with its package)
  // the node line at the foot of the phone menu
  const mobSt = () => {
    const e = $('#mobSt'), n = L.node || {};
    if (e) e.innerHTML = `<span class="dot ${n.active === 'active' ? 'on' : ''}"></span>нода loft${n.version ? ' ' + esc(n.version) : ''} · ${!n.active ? 'нет данных' : n.active === 'active' ? 'работает' : esc(n.active)}`;
  };
  function renderMenuLive() {
    mobSt();
    const vis = MENU.map(g => ({ ...g, items: g.items.filter(i => (!i[2] || pkgOn(i[2])) && L.can(netRight(i[0]), 1)) })).filter(g => g.items.length);
    drawMenu(vis);
  }

  /* ── the loft node: node.conf, lists, relays, access ── */
  // /api/nodecfg reads and writes the node's node.conf as JSON fields. The page
  // edits a copy (L.ndDraft). Apply on the bar writes it as a job. Most
  // settings restart the node (clients reconnect in a few seconds); a change
  // of relays alone is re-read live.
  // Words: relay - an extra node that is one more entry point and forwards to
  // this one (the controller); it enters with a key issued for it here;
  // roster - the signed list of live
  // fronts and relays that clients download to know where to fail over;
  // lists - signed sets of domains and subnets that tell clients what goes
  // through loft; mask - the loft handshake is hidden inside ordinary-looking
  // TLS; its public key (mask_pub, "pbk" in member links) comes from the node
  // token, so a new token means new links.
  L.nd = null; L.ndDraft = null; L.pres = null;
  const FR = [['get', 'HTTP GET', 'Публичный путь по умолчанию. Обычный HTTPS GET, в том числе через CDN.'], ['ws', 'WebSocket', 'Опция. Один WebSocket на путь API. Прямой origin, не CDN.'], ['h2', 'HTTP/2 CONNECT', 'Опция. HTTP/2 CONNECT на прямом origin. Больше объёма, чем GET.'], ['quic', 'QUIC', 'Опция. Своё QUIC по UDP.'], ['h3', 'HTTP/3', 'Опция. HTTP/3 CONNECT поверх QUIC.'], ['l3', 'L3', 'Опция. HTTP/2 CONNECT на прямом origin, внутри — IP-пакеты без mux.']];
  const IN = [['chacha', 'ChaCha20-Poly1305', 'Всегда. Выключить нельзя.', 1], ['aes', 'AES-256-GCM', 'Прямые фронты. GET не подтверждает.', 0], ['aegis', 'AEGIS-128L', 'Прямые фронты. GET не подтверждает. RFC 10032.', 0], ['hiae', 'HiAE', 'Прямые фронты. GET не подтверждает. Клиентам iOS, Android и macOS нужна сборка с -tags hiae.', 0], ['clear', 'Без внутреннего AEAD', 'Только TLS фронта. GET не подтверждает. К такой сессии нельзя присоединять GET.', 0]];
  function loadNode() { return readPage('node', readNode); }
  async function readNode() {
    const [c, p] = await Promise.allSettled([api('GET', '/api/nodecfg'), api('GET', '/api/presence')]);
    if (c.status === 'fulfilled') {
      // Keep the draft and its base version together until Apply or Revert.
      syncNode(c.value);
    } else throw new Error('Настройки ноды не прочитаны: ' + c.reason.message);
    if (p.status === 'fulfilled') L.pres = p.value;
  }
  const ndKeys = ['listen', 'fronts', 'inner', 'get_h2', 'get_down', 'pad_max', 'decoy', 'mask', 'cover_dir', 'get_path', 'ws_path', 'h2_path', 'roster_path', 'lists_path', 'auth_shared', 'trace', 'relays', 'cdn_peers'];
  const ndChanged = () => L.nd && ndKeys.filter(k => JSON.stringify(L.nd[k]) !== JSON.stringify(L.ndDraft[k]));
  function syncNode(current) {
    if (ndChanged()?.length) {
      // A separate list update must not advance the draft's version.
      L.nd.lists = L.ndDraft.lists = current.lists;
      return;
    }
    L.nd = current;
    L.ndDraft = JSON.parse(JSON.stringify(current));
  }
  L.ndSet = (k, v) => { L.ndDraft[k] = v; render(); };
  L.ndFront = (f, on) => { const s = new Set(L.ndDraft.fronts); on ? s.add(f) : s.delete(f); L.ndDraft.fronts = FR.map(x => x[0]).filter(x => s.has(x)); render(); };
  L.ndInner = (k, on) => { const s = new Set(L.ndDraft.inner || []); on ? s.add(k) : s.delete(k); L.ndDraft.inner = IN.filter(x => !x[3] && s.has(x[0])).map(x => x[0]); render(); };
  L.ndRevert = () => { L.ndDraft = JSON.parse(JSON.stringify(L.nd)); render(); toast('Черновик сброшен'); };
  // ndApply sends a snapshot of the draft. Fields the user changed again
  // while the job ran stay in the new draft until the next Apply.
  L.ndApply = once(async () => {
    const sent = JSON.parse(JSON.stringify(L.ndDraft));
    const onlyFleet = ndKeys.filter(k => JSON.stringify(L.nd[k]) !== JSON.stringify(sent[k])).every(k => k === 'relays');
    toast(onlyFleet ? 'Применяю…' : 'Применяю: нода перезапускается…');
    try {
      const v = await job('/api/nodecfg', sent);
      const keep = {};
      ndKeys.forEach(k => { if (JSON.stringify(L.ndDraft[k]) !== JSON.stringify(sent[k])) keep[k] = L.ndDraft[k]; });
      L.nd = v;
      L.ndDraft = Object.assign(JSON.parse(JSON.stringify(v)), keep);
      toast(onlyFleet ? 'Применено: нода перечитала ретрансляторы' : 'Применено: нода перезапущена');
    } catch (e) {
      if (!e.message.includes('node.conf changed since it was opened')) toast(e.message);
      else {
        try { showNodeConflict(await api('GET', '/api/nodecfg')); }
        catch (readError) { toast(readError.message); }
      }
    }
    render();
  });
  function showNodeConflict(current) {
    const local = ndChanged();
    const external = ndKeys.filter(k => JSON.stringify(L.nd[k]) !== JSON.stringify(current[k]));
    const conflicts = external.filter(k => local.includes(k));
    L.ndMerge = () => {
      const edits = Object.fromEntries(local.map(k => [k, L.ndDraft[k]]));
      L.nd = current;
      L.ndDraft = Object.assign(JSON.parse(JSON.stringify(current)), edits);
      closeDlg(); render();
    };
    dialog('Настройки ноды изменились', 'Проверьте черновик после объединения и примените его ещё раз.',
      `<p>На сервере: ${esc(external.join(', ') || 'node.conf')}</p><p>В черновике: ${esc(local.join(', '))}</p>` +
      (conflicts.length ? `<p>Останутся ваши значения: ${esc(conflicts.join(', '))}</p>` : ''),
      `<button type="button" class="btn pri" onclick="LIVE.ndMerge()">Объединить</button><button type="button" class="btn" onclick="closeDlg()">Отмена</button>`);
  }
  // The "not applied yet" bar, shown while the draft differs from the node.
  function ndBar() {
    const ch = ndChanged();
    if (!ch || !ch.length) return '';
    const onlyFleet = ch.every(k => k === 'relays');
    return `<div class="note" role="status"><span><b>Не применено: ${ch.length} ${plural(ch.length, 'настройка', 'настройки', 'настроек')}.</b> <span class="mute">${onlyFleet ? 'Нода перечитает ретрансляторы на лету.' : 'Применение перезапустит ноду: подключения прервутся на несколько секунд.'}</span></span>${L.can('node') ? `<span class="note-acts"><button class="btn sm ghost" type="button" onclick="LIVE.ndRevert()">Отменить</button><button class="btn sm pri" type="button" onclick="LIVE.ndApply()">Применить</button></span>` : ''}</div>`;
  }
  function nodeView() {
    if (!L.can('node', 1)) return pageHead('Нода loft', '') + `<div class="empty"><div class="empty-ic">${ic('i-gear', 28)}</div><b>Нет доступа</b><p>Вашей роли этот раздел не виден.</p></div>`;
    if (!L.nd || readErrors.has('node')) return pendingPage('node', 'Нода loft', loadNode);
    const t = S.tab.node, tabs = [['main', 'Основное'], ['mask', 'Маскировка'], ['relay', 'Ретрансляторы и CDN'], ['lists', 'Списки'], ['access', 'Доступ']];
    return pageHead('Нода loft', 'Сервер оверлея loft: на каком адресе он принимает участников, как прячется за веб-сервером и какие списки раздаёт клиентам.') + ndBar() +
      `<div class="tabs" role="tablist">${tabs.map(([k, x]) => `<button class="tab ${t === k ? 'on' : ''}" role="tab" aria-selected="${t === k}" type="button" onclick="S.tab.node='${k}';render()">${x}</button>`).join('')}</div>` +
      ({ main: ndMain, mask: ndMask, relay: ndRelay, lists: ndLists, access: ndAccess }[t] || ndMain)();
  }
  const dis = () => L.can('node') ? '' : 'disabled';
  // Node tabs. Each draws from L.nd (what the node runs) and L.ndDraft (what
  // the user is editing); every control writes through ndSet. Apply on the
  // bar sends the draft; relays apply without a restart.
  // ndMain: state, listen address, fronts and GET's HTTP/2 connection count.
  function ndMain() {
    const c = L.nd, d = L.ndDraft, n = c.node || {}, udpDecoy = (c.decoy || []).length > 0;
    return blk('Состояние', '', `<div class="card"><dl class="kv" style="margin-bottom:16px"><div><dt>Роль</dt><dd>${c.role === 'relay' ? 'ретранслятор' : 'контроллер'}</dd></div><div><dt>Версия</dt><dd class="mono">${esc((n.version || '').replace(/^loft-node /, '').replace(/ \(.*/, '') || '—')}</dd></div><div><dt>Работает с</dt><dd>${esc(L.since(n.since))}</dd></div>
        <div><dt>Адрес из node.conf</dt><dd class="mono">${esc(c.listen || '—')}</dd></div><div><dt>Ключей участников</dt><dd class="num">${c.member_keys}</dd></div></dl>
        <div class="acts" style="margin:0">${L.can('node') ? `<button class="btn" type="button" onclick="LIVE.ndRestart()">Перезапустить</button>` : ''}<button class="btn" type="button" onclick="LIVE.ndLog()">Журнал службы</button></div></div>`) +
      blk('Подключение', 'Адрес для клиентов попадает в ссылки и профили участников.', grid(`
        <div><div class="fld"><label for="nd1">Роль</label><input id="nd1" value="${c.role === 'relay' ? 'Ретранслятор' : 'Контроллер'}" readonly></div><div class="hint">Контроллер держит участников и ключи. Роль задаётся при установке ноды.</div></div>
        <div class="fld"><label for="nd2">Слушать</label><input id="nd2" class="mono" value="${esc(d.listen)}" ${dis()} onchange="LIVE.ndSet('listen',this.value.trim())"></div>
        <div><div class="fld"><label for="nd3">Адрес для клиентов</label><input id="nd3" class="mono" value="${esc(c.advertise.replace(/^https:\/\//, ''))}" readonly></div><div class="hint">Меняется в мастере установки — шаг «Домен и DNS».</div></div>
        <div><div class="fld"><label for="nd4">Сертификат</label><input id="nd4" class="mono" value="${esc((c.cert_names || []).join(', ') || '—')}${c.cert_until ? ' · до ' + new Date(c.cert_until).toLocaleDateString(LOC()) : ''}" readonly></div><div class="hint">Выпускается в мастере установки и продлевается сам.</div></div>`)) +
      blk('Фронты', 'Публичный путь — GET. Остальные фронты включаются здесь, если нужен прямой origin без CDN.',
        `<div class="rules">${FR.map(([k, l, h]) => `<label class="rule chk" style="cursor:pointer"><input type="checkbox" ${d.fronts.includes(k) ? 'checked' : ''} ${dis()} onchange="LIVE.ndFront('${k}',this.checked)"><span><b>${l}</b> <span class="mono mute">${k}</span><span class="hint" style="display:block;margin:0">${h}${udpDecoy && (k === 'quic' || k === 'h3') ? ' С decoy клиент помечает QUIC Initial (quic_mark / h3_mark).' : ''}</span></span></label>`).join('')}</div>
        <div class="fgrid" style="margin-top:20px"><div><div class="fld"><label for="nd5">Соединений HTTP/2 для GET</label><select id="nd5" ${dis()} onchange="LIVE.ndSet('get_h2',+this.value)">${[1, 2, 3, 4].map(x => `<option ${d.get_h2 === x ? 'selected' : ''}>${x}</option>`).join('')}</select></div><div class="hint">Сколько параллельных HTTP/2-соединений клиент держит для фронта GET.</div></div>
        <div><div class="fld"><label for="nd5b">Тело GET, КиБ</label><input id="nd5b" class="mono" type="number" min="16" max="1024" step="64" value="${Math.round((d.get_down || 262144) / 1024)}" ${dis()} onchange="LIVE.ndSet('get_down', Math.max(16, Math.min(1024, +this.value || 256)) * 1024)"></div><div class="hint">Сколько mux нода кладёт в один HTTP-ответ GET. 256 по умолчанию. Потолок 1024 (slurp клиента 1.0.43).</div></div>
        <div><div class="fld"><label for="nd5c">Pad GET</label><input id="nd5c" class="mono" type="number" min="1" max="16" step="1" value="${d.pad_max || 8}" ${dis()} onchange="LIVE.ndSet('pad_max', Math.max(1, Math.min(16, +this.value || 8)))"></div><div class="hint">Сколько idle-Pad клиент держит в inflight. Status pad_max. 8 по умолчанию. Не больше inflight.</div></div></div>`) +
      blk('Шифрование данных', 'Второй слой внутри TLS. ChaCha20-Poly1305 всегда. Остальные нода подтверждает на прямых фронтах, если клиент просил и галка включена. GET остаётся на ChaCha.',
        `<div class="rules">${IN.map(([k, l, h, always]) => `<label class="rule chk" style="cursor:pointer"><input type="checkbox" ${always || (d.inner || []).includes(k) ? 'checked' : ''} ${always ? 'disabled' : dis()} onchange="LIVE.ndInner('${k}',this.checked)"><span><b>${l}</b> <span class="mono mute">${k}</span><span class="hint" style="display:block;margin:0">${h}</span></span></label>`).join('')}</div>`);
  }
  // ndMask: the decoy web servers (the first takes foreign traffic, the rest
  // are spares), handshake masking, the page shown when there is no decoy,
  // and the request paths of each front.
  function ndMask() {
    const d = L.ndDraft, own = L.can('node');
    return blk('Веб-сервер за нодой', 'Всё, что не похоже на клиента loft, нода молча передаёт веб-серверу. Снаружи сервер выглядит как обычный сайт.',
        table(['Адрес', '', { t: '', r: 1 }], d.decoy.map((a, i) => `<tr><td class="mono">${esc(a)}</td><td>${i ? '' : pill('основной · панель и сайт')}</td><td class="r"><div class="cell-acts">${i && own ? `<button class="icb del" type="button" aria-label="Удалить" onclick="LIVE.ndDecoyDel(${i})">${ic('i-trash')}</button>` : ''}</div></td></tr>`).join('') || '<tr><td colspan="3" class="mute">Нет: всё постороннее сбрасывается.</td></tr>') +
        (own ? `<div class="acts" style="margin-top:16px"><button class="btn" type="button" onclick="LIVE.ndDecoyAdd()">${ic('i-plus')}Добавить адрес</button></div>` : '') + '<p class="hint">Первый адрес принимает постороннее; следующие — запасные.</p>') +
      blk('Маскировка рукопожатия', 'Рукопожатие loft прячется в обычный TLS. Ключ маскировки выводится из токена ноды и входит в ссылки участников (pbk).',
        `<div class="card"><label class="sw" style="margin-bottom:16px"><input type="checkbox" ${d.mask ? 'checked' : ''} ${dis()} aria-label="Маскировка" onchange="LIVE.ndSet('mask',this.checked)"><i></i><span>Маскировать рукопожатие</span></label>
        <div class="uri" id="ndpbk" style="margin-bottom:12px">${esc(L.nd.mask_pub || '—')}</div>${L.nd.mask_pub ? `<div class="acts" style="margin:0"><button class="btn sm" type="button" onclick="LIVE.copy('#ndpbk')">Копировать</button></div>` : ''}</div>`) +
      blk('Сайт для посторонних', 'Что видит браузер, открывший адрес ноды, если веб-сервера за нодой нет.', grid(`<div class="fld"><label for="mk1">Каталог сайта</label><input id="mk1" class="mono" value="${esc(d.cover_dir)}" placeholder="встроенная страница" ${dis()} onchange="LIVE.ndSet('cover_dir',this.value.trim())"></div>`)) +
      blk('Пути запросов', 'Пути, похожие на статику и API обычного сайта. Менять их стоит, только если их кто-то начал блокировать — новые ссылки участникам придётся выдать заново.', grid(
        [['get_path', 'GET'], ['ws_path', 'WebSocket'], ['h2_path', 'HTTP/2 и HTTP/3'], ['roster_path', 'Список ретрансляторов'], ['lists_path', 'Списки']].map(([k, l]) => `<div class="fld"><label for="pp-${k}">${l}</label><input id="pp-${k}" class="mono" value="${esc(d[k])}" ${dis()} onchange="LIVE.ndSet('${k}',this.value.trim())"></div>`).join('')));
  }
  L.ndDecoyDel = i => { const a = L.ndDraft.decoy.slice(); a.splice(i, 1); L.ndSet('decoy', a); };
  L.ndDecoyAdd = () => dialog('Добавить адрес веб-сервера', 'Запасной адрес, куда нода передаёт постороннее, если первый не отвечает.', `<div class="fld"><label for="dc1">Адрес</label><input id="dc1" class="mono" placeholder="127.0.0.1:9443"></div>`,
    `<button class="btn pri" type="button" onclick="LIVE.ndDecoyAddGo()">Добавить</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>`);
  L.ndDecoyAddGo = () => { const v = $('#dc1').value.trim(); if (!/^[^\s:]+:\d+$/.test(v) && !/^\[.+\]:\d+$/.test(v)) { toast('Адрес вида host:port'); return; } closeDlg(); L.ndSet('decoy', L.ndDraft.decoy.concat([v])); };
  // ndRelay: relays with their live state from /api/presence, and the CDN
  // address ranges the node accepts GET requests from.
  function ndRelay() {
    const d = L.ndDraft, own = L.can('node'), live = ((L.pres || {}).relays || []);
    // A standby also shows when it last got the controller's state.
    const st = r => { const l = live.find(x => x.id === r.id); return r.drain ? [pill('выведен'), '0', '—'] : l ? [pill('в сети', 'ok') + (r.replica && l.state_at ? `<div class="hint" style="margin:0">${'копия'} ${agoT(l.state_at)}</div>` : ''), String(l.conns), agoT(l.beat)] : [pill('не в сети'), '—', '—']; };
    const cf = (d.cdn_peers || []).length;
    return blk('Ретрансляторы', 'Другие серверы, которые принимают участников и передают трафик сюда. Ключей и адресов участников у них нет.',
        `<div class="acts">${own ? `<button class="btn pri" type="button" onclick="LIVE.openRelay(-1)">${ic('i-plus')}Добавить ретранслятор</button>` : ''}</div>` +
        table(['Ретранслятор', 'Адрес для клиентов', 'Фронты', 'Вес', 'Состояние', 'Подключений', 'Отклик'], d.relays.map((r, i) => { const s = st(r); return `<tr class="click" onclick="LIVE.openRelay(${i})"><td><b>${esc(r.id)}</b>${r.replica ? ' ' + pill('резерв') : ''}</td><td class="mono">${esc((r.url || '—').replace(/^https:\/\//, ''))}</td><td>${esc((r.fronts || []).join(', ') || 'get')}</td><td class="num">${r.weight || 100}</td><td>${s[0]}</td><td class="num">${s[1]}</td><td>${s[2]}</td></tr>`; }).join('') || `<tr><td colspan="7" class="mute">Ретрансляторов нет.</td></tr>`)) +
      blk('CDN', 'Участники могут подключаться через CDN по фронту GET. Нода принимает запросы со своим именем от адресов CDN.',
        `<div class="card"><label class="chk" style="margin-bottom:16px"><input type="checkbox" ${cf ? 'checked' : ''} ${dis()} onchange="LIVE.ndCDN(this.checked)">Cloudflare</label>
        <dl class="kv"><div><dt>Диапазоны CDN</dt><dd>${cf ? cf + ' ' + plural(cf, 'подсеть', 'подсети', 'подсетей') : 'нет'}</dd></div></dl>${cf && own ? `<div class="acts" style="margin:16px 0 0"><button class="btn sm" type="button" onclick="LIVE.ndCDN(true)">Обновить диапазоны</button></div>` : ''}</div>`);
  }
  // Turning Cloudflare on asks the server for Cloudflare's current ranges
  // (/api/nodecfg/cdn) and puts them into the draft.
  L.ndCDN = async on => {
    if (!on) { L.ndSet('cdn_peers', []); return; }
    try { const r = await api('POST', '/api/nodecfg/cdn', {}); L.ndSet('cdn_peers', r.ranges); toast('Диапазоны Cloudflare получены'); } catch (e) { toast(e.message); render(); }
  };
  L.openRelay = i => {
    const nw = i < 0, r = nw ? { id: '', url: '', fronts: ['get'], weight: 100, drain: false } : L.ndDraft.relays[i], own = L.can('node');
    const rf = r.fronts && r.fronts.length ? r.fronts : ['get'];
    const saved = !nw && (L.nd.relays || []).find(x => x.id === r.id);
    const inst = !own ? '' : !saved ? '<p class="hint" style="margin:0">Ключ и установка появятся, когда ретранслятор будет сохранён.</p>'
      : `<div class="acts" style="margin:0">${saved.key
        ? `<button class="btn sm" type="button" onclick="LIVE.relayShow('${esc(r.id)}')">Показать установку</button><button class="btn sm" type="button" onclick="LIVE.relayKeyAsk('${esc(r.id)}')">Перевыпустить ключ</button>`
        : `<button class="btn sm pri" type="button" onclick="LIVE.relayKey('${esc(r.id)}')">Выпустить ключ</button>`}</div>`;
    dialog(nw ? 'Новый ретранслятор' : 'Ретранслятор ' + esc(r.id), 'Сервер с нодой loft в роли ретранслятора. Он подключается сюда сам, по ключу, выпущенному для него здесь.', `
      <div class="fld"><label for="ry1">Имя</label><input id="ry1" class="mono" value="${esc(r.id)}" ${nw ? '' : 'readonly'} placeholder="de-1"></div>
      <div class="fld"><label for="ry2">Адрес для клиентов</label><input id="ry2" class="mono" value="${esc(r.url)}" placeholder="https://de1.example.net"></div>
      <div><div class="dlg-sec" style="margin:0">Фронты</div><div class="chk-row">${FR.map(([k, l]) => `<label class="chk"><input type="checkbox" data-rf="${k}" ${rf.includes(k) ? 'checked' : ''}>${l}</label>`).join('')}</div></div>
      <div><div class="fld"><label for="ry3">Вес</label><input id="ry3" class="num" value="${r.weight || 100}"></div><div class="hint">Чем больше, тем чаще клиенты выбирают этот ретранслятор (1–255).</div></div>
      <label class="chk"><input id="ry5" type="checkbox" ${r.replica ? 'checked' : ''}>Резервный controller<span class="hint" style="display:block;margin:0">Получает копию настроек и ключей этой ноды и может её заменить: на нём выполняют sudo loft-node -c /etc/loft/node.conf -promote и перезапускают loft-node.</span></label>
      <label class="chk"><input id="ry6" type="checkbox" ${r.auto_promote ? 'checked' : ''}>Повышать автоматически<span class="hint" style="display:block;margin:0">Только для резервного: он сам станет основным, если 5 минут не видит эту ноду и большинство ретрансляторов (не меньше двух) её тоже не видят.</span></label>
      <label class="chk"><input id="ry4" type="checkbox" ${r.drain ? 'checked' : ''}>Вывести<span class="hint" style="display:block;margin:0">Новые клиенты сюда не идут; подключение ретранслятора закрывается.</span></label>
      ${own ? `<div><div class="dlg-sec" style="margin:0 0 6px">Ключ и установка</div>${inst}</div>` : ''}`,
      own ? `<button class="btn pri" type="button" onclick="LIVE.relaySave(${i})">${nw ? 'Добавить' : 'Готово'}</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>${nw ? '' : `<button class="icb del" type="button" aria-label="Удалить ретранслятор" style="margin-left:auto" onclick="LIVE.relayDel(${i})">${ic('i-trash')}</button>`}` : `<button class="btn" type="button" onclick="closeDlg()">Закрыть</button>`);
  };
  L.relaySave = i => {
    const fr = [...document.querySelectorAll('[data-rf]')].filter(x => x.checked).map(x => x.dataset.rf);
    if (!fr.length) { toast('Нужен хотя бы один фронт'); return; }
    const r = { id: $('#ry1').value.trim(), url: $('#ry2').value.trim(), fronts: fr, weight: parseInt($('#ry3').value, 10) || 100, drain: $('#ry4').checked, replica: $('#ry5').checked, auto_promote: $('#ry5').checked && $('#ry6').checked };
    if (!/^[a-z][a-z0-9-]{0,11}$/.test(r.id)) { toast('Имя: латинская буква, затем буквы, цифры или дефис'); return; }
    const all = L.ndDraft.relays.slice();
    if (i < 0) all.push(r); else all[i] = r;
    closeDlg(); L.ndSet('relays', all);
  };
  L.relayDel = i => { const all = L.ndDraft.relays.slice(); all.splice(i, 1); closeDlg(); L.ndSet('relays', all); };
  // Relay key and install. /api/relays/key issues a key (POST) or returns the
  // one the relay has (GET), with the install command and the relay's
  // node.conf built by the server; /api/relays/bundle is the release archive
  // with install-relay.sh added, for a host without GitHub.
  L.relayKey = async id => {
    closeDlg();
    let k;
    try { k = await api('POST', '/api/relays/key', { id }); } catch (e) { toast(e.message); return; }
    await loadNode(); render();
    relayInstall(k, 'Ключ выпущен, нода уже принимает его. Прежний ключ этого ретранслятора больше не действует.');
  };
  L.relayKeyAsk = id => dialog('Перевыпустить ключ?', 'Новый ключ сразу заменит прежний: ретранслятор отключится, пока на нём не установят новый.', '',
    `<button class="btn danger" type="button" onclick="LIVE.relayKey('${esc(id)}')">Перевыпустить</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>`);
  L.relayShow = async id => {
    let k;
    try { k = await api('GET', '/api/relays/key?id=' + encodeURIComponent(id)); } catch (e) { toast(e.message); return; }
    relayInstall(k, 'Ключ хранится на этой ноде — установку можно показать снова.');
  };
  function relayInstall(k, note) {
    L.rk = k;
    const b = a => `/api/relays/bundle?id=${encodeURIComponent(k.id)}&arch=${a}`;
    dialog('Установка ретранслятора ' + esc(k.id), note, `
      <div class="dlg-sec" style="margin:0">Команда для нового сервера</div><div class="uri" id="rkcmd">${esc(k.command)}</div>
      <p class="hint" style="margin:0">Debian или Ubuntu, от root. Скачивает loft-node той же версии, что здесь, и ставит его ретранслятором этой ноды.</p>
      <div class="acts" style="margin:0"><button class="btn sm pri" type="button" onclick="LIVE.copy('#rkcmd')">Копировать команду</button></div>
      <div class="dlg-sec" style="margin:0">Пакет целиком</div>
      <p class="hint" style="margin:0">Для сервера без доступа к GitHub: архив loft-node с install-relay.sh внутри. Распакуйте и запустите install-relay.sh от root.</p>
      <div class="acts" style="margin:0"><a class="btn sm" href="${b('amd64')}">${ic('i-down', 16)}amd64</a><a class="btn sm" href="${b('arm64')}">${ic('i-down', 16)}arm64</a></div>
      <div class="dlg-sec" style="margin:0">Ручная установка</div>
      <p class="hint" style="margin:0">Ключ — в /var/lib/loft/relay.key (права 0600, владелец loft), настройки — в /etc/loft/node.conf.</p>
      <div class="uri" id="rkkey">${esc(k.key)}</div>
      <div class="acts" style="margin:0"><button class="btn sm" type="button" onclick="LIVE.copy('#rkkey')">Копировать ключ</button><button class="btn sm" type="button" onclick="LIVE.download('node.conf', LIVE.rk.config)">${ic('i-down', 16)}node.conf</button></div>`,
      `<button class="btn pri" type="button" onclick="closeDlg()">Готово</button>`);
  }
  // ndLists: the node's signed lists. Unlike other node settings they are not
  // part of the draft: each save writes all lists at once (/api/nodecfg/lists).
  // Reserved list "@" is the profile header (kinds 5–6); named sets carry
  // @dir/@label (kinds 4–5) plus domains/CIDRs.
  const listMeta = arr => {
    const m = { dir: 'via', label: '', dns: '', rest: [] };
    for (const e of arr || []) {
      if (e.startsWith('@dir ')) m.dir = e.slice(5).trim().toLowerCase();
      else if (e.startsWith('@label ') || e.startsWith('@name ')) m.label = e.replace(/^@(?:label|name) /, '');
      else if (e.startsWith('@dns ')) m.dns = e.slice(5).trim();
      else if (!e.startsWith('@')) m.rest.push(e);
    }
    return m;
  };
  const listAddrs = arr => (arr || []).filter(e => e && e[0] !== '@');
  function ndLists() {
    const lists = L.nd.lists || {}, own = L.can('node');
    const header = listMeta(lists['@']);
    const names = Object.keys(lists).filter(n => n !== '@').sort();
    const dirLabel = d => d === 'direct' ? 'Напрямую' : d === 'drop' ? 'Блокировать' : 'Через сервер';
    return blk('Профиль маршрутов', 'Имя и DNS входят в подпись вместе со списками. Клиент ставит этот профиль как операторский и только читает его.',
      `<div class="fld"><label for="lsname">Имя профиля</label><input id="lsname" value="${esc(header.label)}" ${own ? '' : 'readonly'} placeholder="RU напрямую"></div>` +
      `<div class="fld"><label for="lsdns">DNS для прямых</label><input id="lsdns" class="mono" value="${esc(header.dns)}" ${own ? '' : 'readonly'} placeholder="77.88.8.8"></div>` +
      (own ? `<div class="acts"><button class="btn" type="button" onclick="LIVE.saveProfile()">Сохранить профиль</button></div>` : '')) +
      blk('Списки', 'Подписанные нодой списки доменов и подсетей. Клиент сам решает, что из списка вести через сервер, напрямую или блокировать; правила выхода во «Внешних каналах» тоже на них ссылаются.',
      (own ? `<div class="acts"><button class="btn" type="button" onclick="LIVE.openList('')">${ic('i-plus')}Создать список</button><label class="btn" style="cursor:pointer">${ic('i-up')}Загрузить из файла<input type="file" accept=".txt,.list,text/plain" hidden onchange="LIVE.listFile(this)"></label></div>` : '') +
      table(['Список', 'Записей', 'Что внутри'], names.map(n => { const m = listMeta(lists[n]), a = listAddrs(lists[n]); return `<tr class="click" onclick="LIVE.openList('${esc(n)}')"><td class="mono"><b>${esc(n)}</b>${m.label && m.label !== n ? ` <span class="mute">${esc(m.label)}</span>` : ''}</td><td class="num">${a.length.toLocaleString(LOC())}</td><td class="mono mute">${esc(dirLabel(m.dir))}${a.length ? ': ' + esc(a.slice(0, 3).join(', ')) + (a.length > 3 ? ', …' : '') : ''}</td></tr>`; }).join('') || `<tr><td colspan="3" class="mute">Списков нет.</td></tr>`) +
      '<p class="hint">Запись — домен (example.com), домен со всеми поддоменами (.example.com) или подсеть (198.51.100.0/24). Направление списка входит в подпись.</p>');
  }
  const saveLists = async (lists, msg) => {
    toast('Сохраняю списки…');
    try { const v = await job('/api/nodecfg/lists', { lists }); syncNode(v); closeDlg(); toast(msg); } catch (e) { toast(e.message); }
    render();
  };
  L.saveProfile = () => {
    const name = ($('#lsname') || {}).value.trim(), dns = ($('#lsdns') || {}).value.trim();
    const all = { ...(L.nd.lists || {}) };
    const h = [];
    if (name) h.push('@label ' + name);
    if (dns) h.push('@dns ' + dns);
    if (h.length) all['@'] = h; else delete all['@'];
    saveLists(all, 'Профиль сохранён — нода перечитала списки');
  };
  L.openList = name => {
    const nw = !name, raw = nw ? [] : (L.nd.lists[name] || []), own = L.can('node'), m = listMeta(raw);
    dialog(nw ? 'Новый список' : 'Список ' + esc(name), 'По записи на строку: домен, .домен со всеми поддоменами или подсеть.', `
      <div class="fld"><label for="ls1">Имя</label><input id="ls1" class="mono" value="${esc(name)}" ${nw ? '' : 'readonly'} placeholder="blocked"></div>
      <div class="fld"><label for="lslabel">Подпись</label><input id="lslabel" value="${esc(m.label)}" ${own ? '' : 'readonly'} placeholder="Russia"></div>
      <div class="fld"><label for="lsdir">Направление</label><select id="lsdir" ${own ? '' : 'disabled'}><option value="via"${m.dir === 'via' ? ' selected' : ''}>Через сервер</option><option value="direct"${m.dir === 'direct' ? ' selected' : ''}>Напрямую</option><option value="drop"${m.dir === 'drop' ? ' selected' : ''}>Блокировать</option></select></div>
      <div class="fld"><label for="ls2">Записи</label><textarea id="ls2" class="mono ta" rows="10" ${own ? '' : 'readonly'}>${esc(m.rest.join('\n'))}</textarea></div>`,
      own ? `<button class="btn pri" type="button" onclick="LIVE.listSave(${nw})">${nw ? 'Создать' : 'Сохранить'}</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>${nw ? '' : `<button class="icb del" type="button" aria-label="Удалить список" style="margin-left:auto" onclick="LIVE.listDel('${esc(name)}')">${ic('i-trash')}</button>`}` : `<button class="btn" type="button" onclick="closeDlg()">Закрыть</button>`);
  };
  const entries = t => [...new Set(t.split(/\r?\n/).map(x => x.replace(/#.*/, '').trim()).filter(Boolean))];
  L.listSave = nw => {
    const n = $('#ls1').value.trim().toLowerCase(), rest = entries($('#ls2').value).filter(x => x[0] !== '@');
    const dir = ($('#lsdir') || {}).value || 'via', label = (($('#lslabel') || {}).value || '').trim();
    if (n === '@' || !/^[a-z0-9][a-z0-9._-]{0,31}$/.test(n)) { toast('Имя списка: строчная латиница, цифры, точка, дефис'); return; }
    if (nw && L.nd.lists[n]) { toast('Список с таким именем уже есть'); return; }
    if (!rest.length) { toast('В списке нет записей'); return; }
    const e = ['@dir ' + dir];
    if (label) e.push('@label ' + label);
    saveLists({ ...L.nd.lists, [n]: e.concat(rest) }, 'Список сохранён — нода перечитала списки');
  };
  L.listDel = n => { const all = { ...L.nd.lists }; delete all[n]; saveLists(all, 'Список удалён'); };
  L.listFile = inp => {
    const f = inp.files[0]; inp.value = '';
    if (!f) return;
    f.text().then(t => { L.openList(''); $('#ls1').value = f.name.replace(/\.[^.]*$/, '').toLowerCase().replace(/[^a-z0-9._-]+/g, '-').slice(0, 32); $('#ls2').value = entries(t).filter(x => x[0] !== '@').join('\n'); });
  };
  // ndAccess: the controller's public key (clients check signatures of the
  // roster and lists with it), the shared token, the node token change and
  // the session trace log.
  // rollProgress is "moved N / M" over the devices connected now, from the
  // controller key each client named in its Hello.
  function rollProgress() {
    const k = (L.pres || {}).keys || {}, cur = k.current || 0, tot = cur + (k.old || 0);
    return tot ? ` ${'Уже перешли (из подключённых сейчас)'}: ${cur} / ${tot}.` : '';
  }
  function ndAccess() {
    const d = L.ndDraft, own = L.can('node'), pub = L.nd.controller_pub || '';
    return blk('Ключ контроллера', 'Клиенты сверяют по нему подпись списка ретрансляторов и списков. Входит в файл .loft.',
        `<div class="uri" id="ctlpub" style="margin-bottom:12px">${pub ? 'ed25519:' + esc(pub) : '—'}</div>` +
        (L.nd.key_roll_until ? `<p class="hint">${'Идёт смена ключа до'} ${new Date(L.nd.key_roll_until * 1000).toLocaleDateString(LOC())}. ${'Клиенты и ретрансляторы со старым ключом переходят на новый сами.'}${rollProgress()}</p>` : '') +
        `<div class="acts"><button class="btn sm" type="button" onclick="LIVE.copy('#ctlpub')">Копировать</button>${own && pub ? `<button class="btn sm" type="button" onclick="LIVE.ctlRollAsk()">Сменить ключ…</button>` : ''}</div>`) +
      blk('Общий токен', 'Вход по одному токену вместо личных ключей. Работает, только пока в сети нет ни одного участника с ключом.',
        `<label class="sw"><input type="checkbox" ${d.auth_shared ? 'checked' : ''} ${dis()} aria-label="Общий токен" onchange="LIVE.ndSet('auth_shared',this.checked)"><i></i><span>Разрешить вход по общему токену</span></label>`) +
      (own ? blk('Смена токена ноды', 'Меняет ключ маскировки (pbk). Ключ контроллера, ключи участников и ретрансляторов остаются; при включённой маскировке ссылки участников придётся выдать заново.',
        `<button class="btn danger" type="button" onclick="LIVE.ndTokenAsk()">Сменить токен…</button>`) : '') +
      blk('Диагностика', '', `<label class="sw"><input type="checkbox" ${d.trace ? 'checked' : ''} ${dis()} aria-label="Журнал сессий" onchange="LIVE.ndSet('trace',this.checked)"><i></i><span>Писать журнал сессий <span class="mute">/var/lib/loft/trace.log</span></span></label>`);
  }
  // ctlRollAsk / ctlRoll: replace the controller key (/api/nodecfg/ctlroll,
  // a job: the node restarts). The old key signs a hand-over that the node
  // publishes for the chosen days, so clients and relays that pin it move to
  // the new key by themselves.
  L.ctlRollAsk = () => dialog('Сменить ключ контроллера?', 'Нода перезапустится и начнёт подписывать новым ключом. Старый ключ подпишет передачу: клиенты и ретрансляторы, которые его знают, перейдут на новый сами, если выйдут в сеть за это время. Остальным нужна будет новая ссылка.',
    `<div class="fld"><label for="cr1">Срок перехода</label><select id="cr1"><option value="7">7 дней</option><option value="30" selected>30 дней</option><option value="90">90 дней</option></select></div>`,
    `<button class="btn danger" type="button" onclick="LIVE.ctlRoll()">Сменить ключ</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>`);
  L.ctlRoll = async () => {
    const days = parseInt($('#cr1').value, 10) || 30;
    closeDlg(); toast('Меняю ключ: нода перезапускается…');
    try { const v = await job('/api/nodecfg/ctlroll', { days }); syncNode(v); toast('Ключ контроллера сменён'); } catch (e) { toast(e.message); }
    render();
  };
  L.ndTokenAsk = () => dialog('Сменить токен ноды?', 'Нода перезапустится. При маскировке участники получат новый ключ pbk только с новыми ссылками.', '',
    `<button class="btn danger" type="button" onclick="LIVE.ndToken()">Сменить токен</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>`);
  L.ndToken = async () => { closeDlg(); toast('Меняю токен: нода перезапускается…'); try { const v = await job('/api/nodecfg/token', {}); syncNode(v); toast('Токен ноды сменён'); } catch (e) { toast(e.message); } render(); };
  L.ndRestart = async () => { toast('Перезапускаю ноду…'); try { await job('/api/node/restart', {}); toast('Нода перезапущена'); await loadNode(); } catch (e) { toast(e.message); } render(); };
  L.ndLog = async () => {
    try { const l = await api('GET', '/api/nodecfg/log'); dialog('Журнал службы loft-node', 'Последние 300 строк.', `<div class="joblog" style="max-height:60vh;overflow:auto">${esc(l.text || '—')}</div>`, `<button class="btn" type="button" onclick="closeDlg()">Закрыть</button>`); } catch (e) { toast(e.message); }
  };

  /* who is online: the node's report, the panel's memory of last seen.
     EXTRA[3]: 0 offline, 1 online idle, 2 online with mux traffic since last sample.
     EXTRA[4]: left LED warn (old key / stuck / via relay). EXTRA[5]: why, Russian. */
  // /api/presence fills the mock's EXTRA table, which the Members and
  // Segments screens read: [client and front, online / devices, last seen,
  // online flag]. Relays' live state comes in the same answer.
  const STUCK_MS = 120000;
  function viaRelay(from, relays) {
    if (!from || !relays || !relays.length) return false;
    const host = String(from).replace(/^\[/, '').split(']')[0].split(':')[0];
    if (!host) return false;
    return relays.some(r => {
      try { return new URL(r.url).hostname === host; } catch (e) { return false; }
    });
  }
  let presenceRead;
  function loadPresence(ledsOnly) {
    if (!presenceRead) presenceRead = readPresence().finally(() => { presenceRead = null; });
    return presenceRead.then(() => { if (ledsOnly) paintPortLeds(); });
  }
  async function readPresence() {
    try { L.pres = await api('GET', '/api/presence'); } catch (e) { return; }
    const actOn = !!L.portActivity;
    L.portBytes = L.portBytes || {}; L.portAct = L.portAct || {}; L.portUp = L.portUp || {};
    const now = Date.now();
    const relays = L.pres.relays || [];
    for (const id of Object.keys(L.pres.members || {})) {
      const x = L.pres.members[id];
      const sum = (x.rx || 0) + (x.tx || 0);
      const prev = L.portBytes[id];
      if (x.online && prev != null && sum > prev) L.portAct[id] = now;
      L.portBytes[id] = sum;
      if (x.online) { if (!L.portUp[id]) L.portUp[id] = now; }
      else { delete L.portUp[id]; delete L.portAct[id]; }
      const recent = x.online && L.portAct[id] && (now - L.portAct[id] < 20000);
      let extra = x.online ? (actOn && recent ? 2 : 1) : 0;
      const oldKey = x.key === 'old';
      const stuck = x.online && L.portUp[id] && (now - L.portUp[id] >= STUCK_MS) && !(L.portAct[id] && now - L.portAct[id] < STUCK_MS);
      const via = x.online && viaRelay(x.from, relays);
      const why = oldKey ? 'старый ключ' : stuck ? 'нет трафика' : via ? 'через релей' : '';
      EXTRA[id] = [MEMBER_FRONTS[x.front] || PROTO_L[x.front] || (x.front ? 'loft · ' + x.front : 'loft'), `${x.online} / ${Math.max(x.devices, x.online)}`, x.online ? 'сейчас' : agoT(x.last), extra, !!why, why, x.online];
    }
  }
  function paintPortLeds() {
    document.querySelectorAll('.face .port[data-mid]').forEach(port => {
      const x = EXTRA[port.dataset.mid] || [];
      const count = port.querySelector('.port-count');
      if (count) {
        count.hidden = !x[3] || !(x[6]>1) || port.classList.contains('off');
        count.textContent = count.hidden ? '' : String(x[6]);
      }
      const leds = port.querySelectorAll('i.led');
      if (leds.length >= 2) {
        leds[0].classList.toggle('on', !!x[3]);
        leds[0].classList.toggle('warn', !!x[4]);
        leds[1].classList.toggle('on', x[3] === 2);
      } else if (leds[0]) {
        leds[0].classList.toggle('on', !!x[3]);
        leds[0].classList.toggle('warn', !!x[4]);
        leds[0].classList.remove('act');
      }
    });
  }
  L.loadPresence = loadPresence;

  /* The member window's Connections tab. connsOf() in the page calls this to
     get the real devices attached now, built from /api/presence. Each entry
     fills one card: identity (just the instance id and overlay address — the
     node does not report the client program or version), front, path (direct
     or through a relay), address, time online, and traffic. */
  const connBytes = n => { n = n || 0; if (n < 1024) return n + ' Б'; const u = ['КБ', 'МБ', 'ГБ', 'ТБ']; let i = -1; do { n /= 1024; i++; } while (n >= 1024 && i < 3); return n.toFixed(n < 10 ? 1 : 0) + ' ' + u[i]; };
  const connSince = v => { if (!v || String(v).startsWith('0001')) return '—'; const s = (Date.now() - new Date(v)) / 1000; return s < 90 ? 'меньше минуты' : s < 3600 ? Math.round(s / 60) + ' мин' : s < 86400 ? Math.round(s / 3600) + ' ч' : Math.round(s / 86400) + ' дн.'; };
  const shortInst = v => { v = String(v || ''); return v.length > 12 ? v.slice(0, 4) + '…' + v.slice(-4) : v; };
  const relayIdFor = (from, relays) => {
    if (!from || !relays || !relays.length) return '';
    const host = String(from).replace(/^\[/, '').split(']')[0].split(':')[0];
    if (!host) return '';
    const hit = relays.find(r => { try { return new URL(r.url).hostname === host; } catch (e) { return false; } });
    return hit ? hit.id : '';
  };
  window.liveConns = id => {
    const m = L.pres && L.pres.members && L.pres.members[id];
    if (!m || !m.conns || !m.conns.length) return [];
    const relays = (L.pres.relays || []);
    return m.conns.map(c => ({
      prog: c.platform || PROTO_L[c.front] || '', ver: '', member: id, device: c.device || '',
      forward: !!c.device && L.can('forward'),
      inst: c.device ? c.device.slice(-10) : shortInst(c.inst), ov: c.ip || '—', tagged: c.tagged || [],
      front: c.front || '', relay: relayIdFor(c.from, relays),
      addr: c.from || '—', since: connSince(c.since), seen: 'сейчас',
      rx: connBytes(c.rx), tx: connBytes(c.tx),
    }));
  };

  /* ── Mail: domains, boxes, aliases, DNS; the helper writes the daemons' files ── */
  // /api/mail is the whole mail state; writes answer with it again. L.mlDom is
  // the mail domain on screen. /api/mail/dns checks that domain's records
  // (MX, SPF, DKIM, DMARC, PTR) against what they should be, /api/mail/stats
  // gives queue and daily counters. The server is mail.<domain>.
  L.ml = null; L.mlDom = null; L.mlDNS = null; L.mlStats = null;
  const ML_EMPTY = { installed: false, domains: [], boxes: [], aliases: [], services: [], users: [], zones: [], web_hosts: [] };
  async function loadMail() {
    try { L.ml = await api('GET', '/api/mail'); } catch (e) { toast('Почта не прочитана: ' + e.message); L.ml = L.ml || ML_EMPTY; }
    if (!L.mlDom || !L.ml.domains.some(d => d.name === L.mlDom)) L.mlDom = (L.ml.domains[0] || {}).name || null;
  }
  async function loadMailDNS() {
    L.mlDNS = null;
    if (!L.mlDom) return;
    try { L.mlDNS = await api('GET', '/api/mail/dns?domain=' + encodeURIComponent(L.mlDom)); } catch (e) { L.mlDNS = { error: e.message }; }
  }
  async function loadMailStats() { try { L.mlStats = await api('GET', '/api/mail/stats'); } catch (e) { /* the line stays out */ } }
  const mlRe = () => { if (S.route === 'mail') render(); };
  const inDom = (a, d) => a.endsWith('@' + d);
  const gb = mb => mb >= 1024 ? (mb / 1024).toFixed(mb % 1024 ? 1 : 0) + ' ГБ' : Math.round(mb) + ' МБ';
  const usedCell = b => {
    const u = b.used_mb || 0, q = b.quota_mb, g = mb => String(+(mb / 1024).toFixed(mb >= 10240 ? 0 : 1));
    const t = !q ? gb(u) + ' · без ограничения' : q >= 1024 ? `${g(u)} / ${g(q)} ГБ` : `${Math.round(u)} / ${q} МБ`;
    return `<span class="qbar"><i style="width:${q ? Math.min(100, Math.round(u / q * 100)) : 0}%"></i></span><span class="num mute" style="margin-left:8px">${t}</span>`;
  };
  const boxState = b => !b.enabled ? pill('выключен') : b.send_only ? pill('только отправка', 'ok') : pill('активен', 'ok');
  const SVC = { postfix: 'Postfix · SMTP', dovecot: 'Dovecot · IMAP', opendkim: 'OpenDKIM · подпись', rspamd: 'Rspamd · антиспам' };
  const svcPill = s => s === 'active' ? pill('работает', 'ok') : s === 'absent' ? pill('не установлен', 'busy') : s === 'activating' ? pill('запускается…', 'busy') : pill('не работает', 'warn');
  const REC = { mx: 'MX', spf: 'SPF', helo: 'SPF', dkim: 'DKIM', dmarc: 'DMARC' };
  const recPill = r => r.state === 'ok' ? pill(r.now ? 'своя запись' : 'совпадает', 'ok') : r.state === 'missing' ? pill('нет записи', 'warn') : pill('другое значение', 'warn');
  const evRow = (k, name, val, right, plain) => `<div class="ev"><span class="mono" style="flex:0 0 64px">${k}</span><span style="flex:1 1 auto;min-width:0"><span class="mono" style="display:block;overflow-wrap:anywhere">${name}</span>${val ? `<span class="${plain ? '' : 'mono '}hint" style="display:block;margin:2px 0 0;overflow-wrap:anywhere">${val}</span>` : ''}</span><span>${right}</span></div>`;
  // Long TXT values (DKIM) are cut on screen; the button copies them whole.
  const longVal = v => v.length <= 72 ? esc(v) : `${esc(v.slice(0, 64))}… <button class="btn sm" type="button" style="margin-left:4px" onclick="navigator.clipboard.writeText(${esc(JSON.stringify(v))}).then(()=>toast('Значение скопировано'))">Скопировать</button>`;

  function mailView() {
    if (!L.can('mail', 1)) return pageHead('Почта', '') + `<div class="empty"><div class="empty-ic">${ic('i-gear', 28)}</div><b>Нет доступа</b><p>Вашей роли этот раздел не виден.</p></div>`;
    if (!L.ml) { loadMail().then(() => Promise.all([loadMailDNS(), loadMailStats()])).then(mlRe); return pageHead('Почта', '') + '<p class="mute">Загружаю…</p>'; }
    const M = L.ml, own = L.can('mail');
    const head = pageHead('Почта', 'Почтовые домены, ящики и псевдонимы, записи DNS для доставки и службы почты.');
    if (!M.installed) return head + `<div class="empty"><div class="empty-ic">${ic('i-gear', 28)}</div><b>Почтовый сервер не установлен</b><p>Поставьте пакет «Почтовый сервер» в <a href="#packages">Пакетах</a> — домены и ящики заводятся здесь.</p></div>`;
    const bad = M.error ? `<div class="note bad" role="alert"><span><b>Настройка почты не применилась.</b> <span class="mute">${esc(ru(M.error))} Почта работает с прежними настройками.</span></span>${own ? `<span class="note-acts"><button class="btn sm" type="button" onclick="LIVE.mailApply()">Применить снова</button></span>` : ''}</div>` : '';
    if (!M.domains.length) return head + bad + `<div class="empty"><div class="empty-ic">${ic('i-gear', 28)}</div><b>Почтовых доменов нет</b><p>Добавьте домен — сервер начнёт принимать для него почту.</p>${own ? `<button class="btn pri" type="button" onclick="LIVE.openMDom('')">${ic('i-plus')}Новый домен</button>` : ''}</div>`;
    const D = M.domains.find(d => d.name === L.mlDom) || M.domains[0], h = 'mail.' + D.name;
    const boxes = M.boxes.filter(b => inDom(b.address, D.name)), al = M.aliases.filter(a => inDom(a.from, D.name));
    let o = head + bad + `<div class="netbar"><div class="fld" style="margin:0;min-width:220px"><label for="mdz">Домен</label><select id="mdz" onchange="LIVE.pickMDom(this.value)">${M.domains.map(d => `<option ${d.name === D.name ? 'selected' : ''} value="${esc(d.name)}">${esc(d.name)}${d.enabled ? '' : ' · выключен'}</option>`).join('')}</select></div>
      ${own ? `<button class="btn" type="button" style="align-self:flex-end" onclick="LIVE.openMDom('${esc(D.name)}')">Настройки домена</button><button class="btn" type="button" style="align-self:flex-end" onclick="LIVE.openMDom('')">${ic('i-plus')}Новый домен</button>` : ''}</div>`;
    if (!D.enabled) o += `<div class="note" role="status"><span><b>Домен выключен.</b> <span class="mute">Ящики хранятся, но почту для ${esc(D.name)} сервер не принимает и войти в них нельзя.</span></span></div>`;
    const canWeb = own && M.web_hosts.includes(h);
    o += blk('Ящики', '', `<div class="acts">${own ? `<button class="btn pri" type="button" onclick="LIVE.openBox(-1)">${ic('i-plus')}Новый ящик</button>` : ''}${M.web_hosts.includes(h) ? `<a class="btn" href="https://${esc(h)}/" target="_blank" rel="noopener">Открыть веб-почту</a>` : ''}</div>` +
      table(['Адрес', 'Владелец', 'Занято', 'Пересылка', 'Состояние'], boxes.map(b => `<tr class="click" onclick="LIVE.openBox(${M.boxes.indexOf(b)})"><td class="mono"><b>${esc(b.address)}</b>${canWeb && b.enabled ? ` <button class="btn sm" type="button" onclick="event.stopPropagation();LIVE.mailLogin(${esc(JSON.stringify(b.address))})">Войти</button>` : ''}</td><td>${esc(b.owner || '—')}</td><td>${usedCell(b)}</td><td class="mono mute" style="white-space:normal">${esc((b.forwards || []).join(', ') || '—')}</td><td>${boxState(b)}</td></tr>`).join('') || `<tr><td colspan="5" class="mute">Ящиков нет.</td></tr>`));
    o += blk('Псевдонимы', 'Адреса без своего ящика: письма уходят в указанные ящики.', (own ? `<div class="acts"><button class="btn" type="button" onclick="LIVE.openAlias(-1)">${ic('i-plus')}Добавить псевдоним</button></div>` : '') +
      table(['Адрес', 'Куда'], al.map(a => `<tr class="click" onclick="LIVE.openAlias(${M.aliases.indexOf(a)})"><td class="mono">${esc(a.from)}</td><td class="mono mute" style="white-space:normal">${esc(a.to.join(', '))}</td></tr>`).join('') +
        `<tr class="click" onclick="LIVE.openMDom('${esc(D.name)}')"><td class="mono mute">*@${esc(D.name)}</td><td class="mute">${(D.catch_all || []).length ? `<span class="mono">${esc(D.catch_all.join(', '))}</span>` : 'ловить всё — выключено'}</td></tr>`));
    o += `<div class="cards">` + mailDNSCard(D, own) + mailSvcCard(M, h, own) + `</div>`;
    return o;
  }
  // The DNS card: each record with its state (ok, missing, differs). When the
  // zone has a DNS provider (N.api), "create missing" lets the server write
  // the records itself; otherwise the user enters them at the registrar.
  function mailDNSCard(D, own) {
    const N = L.mlDNS, h = 'mail.' + D.name;
    let c = `<section class="card"><div class="card-h"><h2>Записи DNS</h2><button class="btn sm" type="button" style="margin-left:auto" onclick="LIVE.mailCheck()">Проверить</button></div>`;
    if (!N) return c + '<p class="mute">Проверяю записи…</p></section>';
    if (N.error) return c + `<p class="mute">${esc(ru(N.error))}</p></section>`;
    const want = r => longVal((r.prio ? r.prio + ' ' : '') + r.value);
    c += N.records.map(r => evRow(REC[r.key] || r.type, esc(r.name), r.state === 'differs' ? `${longVal(r.now || '—')}<br>нужно: ${want(r)}` : r.state === 'ok' && r.now ? longVal(r.now) : want(r), recPill(r))).join('');
    c += (N.ptr || []).map(p => evRow('PTR', esc(p.ip), esc(p.now ? p.now + (p.state === 'ok' ? '' : ' · нужно ' + p.want) : 'нет · нужно ' + p.want), p.state === 'ok' ? pill('совпадает', 'ok') : pill('задаётся у хостера', 'warn'))).join('');
    c += evRow('TLS', esc(h), D.cert ? 'сертификат до ' + new Date(D.cert_until).toLocaleDateString(LOC()) : 'сертификата нет: почтовые программы предупредят о самоподписанном', D.cert ? pill('есть', 'ok') : own ? `<button class="btn sm" type="button" onclick="LIVE.mailCert('${esc(D.name)}')">Выпустить</button>` : pill('нет', 'warn'), true);
    if (own && N.api && N.records.some(r => r.auto)) c += `<div class="acts" style="margin:16px 0 8px"><button class="btn" type="button" onclick="LIVE.mailDNSFix()">Создать недостающие</button></div>`;
    const ptr = (N.ptr || []).filter(p => p.state !== 'ok').map(p => p.ip);
    c += `<p class="hint" style="margin:${own && N.api ? 0 : '16px 0 0'}">${N.api ? `Зона ${esc(N.zone)} ведётся через DNS-провайдера — панель создаст недостающие и поправит чужой MX, A и DKIM; чужие SPF и DMARC не трогает.` : N.zone ? `Зона ${esc(N.zone)} ведётся вручную: внесите эти записи у регистратора.` : 'Домена нет в «Доменах»: внесите записи у регистратора или добавьте зону с DNS-провайдером.'}${ptr.length ? ` PTR для ${esc(ptr.join(', '))} ставится в кабинете хостера: <span class="mono">${esc((N.ptr[0] || {}).want || '')}</span>.` : ''}</p></section>`;
    return c;
  }
  function mailSvcCard(M, h, own) {
    const st = L.mlStats;
    return `<section class="card"><div class="card-h"><h2>Службы</h2></div>` +
      M.services.map(s => `<div class="ev"><span style="flex:1 1 auto">${SVC[s.key] || esc(s.key)}</span>${svcPill(s.state)}</div>`).join('') +
      (st ? `<p class="hint" style="margin:12px 0 0">Очередь отправки: ${st.queue} · за сутки доставлено в ящики ${st.received}, отправлено ${st.sent}, отклонено ${st.rejected}.</p>` : '') +
      `<dl class="kv" style="margin-top:16px"><div><dt>IMAP</dt><dd class="mono">${esc(h)}:993 · SSL/TLS</dd></div><div><dt>SMTP</dt><dd class="mono">${esc(h)}:465 · SSL/TLS, 587 · STARTTLS</dd></div><div><dt>Логин</dt><dd>адрес ящика целиком</dd></div><div><dt>HELO</dt><dd class="mono">${esc(M.helo || '—')}${own ? ` <button class="btn sm" type="button" onclick="LIVE.openHelo()">Изменить</button>` : ''}</dd></div></dl></section>`;
  }
  L.pickMDom = d => { L.mlDom = d; loadMailDNS().then(mlRe); render(); };
  L.mailCheck = async () => { L.mlDNS = null; render(); toast('Проверяю записи в DNS…'); await loadMailDNS(); render(); };
  // A save answers with the whole state; a failed apply comes back as an
  // error and is shown from the reloaded state.
  async function mailPost(path, body, done) {
    toast('Сохраняю…');
    let ok = false;
    try { L.ml = await api('POST', path, body); closeDlg(); if (done) toast(done); ok = true; } catch (e) { toast(e.message); await loadMail(); }
    if (!L.ml.domains.some(d => d.name === L.mlDom)) L.mlDom = (L.ml.domains[0] || {}).name || null;
    render(); loadMailDNS().then(mlRe);
    return ok;
  }
  L.mailApply = () => mailPost('/api/mail/apply', {}, 'Настройка почты применена');
  // HELO is one name for the whole server (Postfix myhostname / EHLO), not
  // per domain. Empty field returns to mail.<first enabled domain>. PTR of
  // the public address must match it.
  L.openHelo = () => {
    const auto = L.ml.helo_auto || '';
    dialog('Имя HELO', 'Postfix представляется этим именем в SMTP (EHLO). PTR внешнего адреса и A-запись имени должны совпадать с ним — иначе чужие серверы не доверяют исходящей почте.', `
      <div><div class="fld"><label for="mh1">Имя HELO</label><input id="mh1" class="mono" value="${esc(L.ml.helo_set || '')}" placeholder="${esc(auto)}"></div><div class="hint">Пустое поле — mail первого включённого домена.</div></div>`,
      `<button class="btn pri" type="button" onclick="LIVE.heloSave()">Сохранить</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>`);
  };
  L.heloSave = () => mailPost('/api/mail/helo', { helo: ($('#mh1').value || '').trim().toLowerCase() }, 'HELO сохранён');
  L.mailCert = async d => {
    toast('Выпускаю сертификат для mail.' + d + '…');
    try { await job('/api/mail/cert', { domain: d }); toast('Сертификат для mail.' + d + ' выпущен'); } catch (e) { toast(e.message); }
    await loadMail(); render();
  };
  L.mailDNSFix = once(async () => {
    toast('Создаю записи DNS…');
    try { const r = await api('POST', '/api/mail/dns', { domain: L.mlDom }); toast(r.created ? 'Создано записей: ' + r.created : 'Создавать нечего'); } catch (e) { toast(e.message); }
    await L.mailCheck();
  });
  const addrs = v => v.split(/[\s,;]+/).map(x => x.trim()).filter(Boolean);
  L.openMDom = name => {
    const nw = !name, D = nw ? { name: '', enabled: true, dkim: true, catch_all: [], selector: '' } : L.ml.domains.find(d => d.name === name);
    const zl = (L.ml.zones || []).filter(z => !L.ml.domains.some(d => d.name === z)).map(z => `<option value="${esc(z)}">`).join('');
    dialog(nw ? 'Новый почтовый домен' : 'Домен ' + esc(name), nw ? 'Сервер станет принимать почту для домена. Записи DNS и сертификат для mail.&lt;домен&gt; — на этой же странице.' : '', `
      <div><div class="fld"><label for="md1">Домен</label><input id="md1" class="mono" value="${esc(D.name)}" placeholder="example.net" ${nw ? '' : 'readonly'} list="mdl"><datalist id="mdl">${zl}</datalist></div><div class="hint">Имя почтового сервера — mail.${esc(D.name) || '&lt;домен&gt;'}: MX, IMAP и SMTP для программ, веб-почта.</div></div>
      <label class="chk"><input id="md4" type="checkbox" ${D.enabled ? 'checked' : ''}><span>Принимать почту<span class="hint" style="display:block;margin:0">Выключенный домен хранит ящики, но писем не принимает.</span></span></label>
      <label class="chk"><input id="md5" type="checkbox" ${D.dkim ? 'checked' : ''}>Подписывать исходящие письма DKIM</label>
      <div><div class="fld"><label for="md2">Ловить всё — письма на несуществующие адреса</label><input id="md2" class="mono" value="${esc((D.catch_all || []).join(', '))}" placeholder="пусто — отказывать"></div><div class="hint">Ящики этого сервера или внешние адреса, через запятую. Ловушка собирает спам — включайте, только если нужна.</div></div>
      <details class="adv"><summary>Дополнительно</summary><div class="fld" style="margin-top:12px"><label for="md3">Селектор DKIM</label><input id="md3" class="mono" value="${esc(D.selector || 'mail')}"></div><div class="hint">Смена селектора создаёт новый ключ; старая запись в DNS станет не нужна.</div></details>`,
      `<button class="btn pri" type="button" onclick="LIVE.mdSave(${nw})">${nw ? 'Добавить' : 'Сохранить'}</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>${nw ? '' : `<button class="icb del" type="button" aria-label="Удалить домен" style="margin-left:auto" onclick="LIVE.mdDel('${esc(name)}')">${ic('i-trash')}</button>`}`);
  };
  L.mdSave = async nw => {
    const name = $('#md1').value.trim().toLowerCase(), sel = $('#md3').value.trim();
    if (nw) L.mlDom = name;
    await mailPost('/api/mail/domain', { name, enabled: $('#md4').checked, dkim: $('#md5').checked, selector: sel === 'mail' ? '' : sel, catch_all: addrs($('#md2').value) }, nw ? 'Домен ' + name + ' добавлен' : 'Домен сохранён');
  };
  // The DNS box shows when the domain is in a zone of the Domains screen: then
  // the panel may have made its records there and can take them away again.
  L.mdDel = name => {
    const inZone = (L.ml.zones || []).some(z => name === z || name.endsWith('.' + z));
    dialog(`Удалить почтовый домен «${esc(name)}»?`, 'Уйдут его ящики и псевдонимы, сервер перестанет принимать для него почту.',
      '<label class="chk"><input id="mdd" type="checkbox">Удалить и письма с диска</label>' +
      (inZone ? '<label class="chk"><input id="mdn" type="checkbox" checked>Удалить записи DNS, которые создала панель (MX, DKIM, SPF, DMARC, mail)</label>' : ''),
      `<button class="btn danger" type="button" onclick="LIVE.mdDelGo('${esc(name)}')">Удалить</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>`);
  };
  // The answer says how many DNS records went and, in note, what stayed.
  L.mdDelGo = async name => {
    const dns = !!($('#mdn') && $('#mdn').checked);
    if (!await mailPost('/api/mail/domain', { name, delete: true, drop_mail: $('#mdd').checked, drop_dns: dns }, '')) return;
    const n = L.ml.dns_removed || 0;
    toast(L.ml.note ? 'Домен удалён. ' + L.ml.note : n ? 'Домен удалён, записей DNS удалено: ' + n : 'Домен удалён');
  };
  const QUOTAS = [[1024, '1 ГБ'], [3072, '3 ГБ'], [10240, '10 ГБ'], [0, 'без ограничения']];
  // A 14-character password from the browser's crypto RNG, without look-alike
  // characters (no l, o, I, O, 0, 1); shown in clear so it can be passed on.
  L.genPw = id => {
    const a = 'abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789', b = new Uint8Array(14);
    crypto.getRandomValues(b);
    const el = $('#' + id); el.value = Array.from(b, x => a[x % a.length]).join(''); el.type = 'text';
    el.dispatchEvent(new Event('input'));
  };
  L.openBox = i => {
    const nw = i < 0, D = L.mlDom, b = nw ? { address: '', owner: L.me.login, quota_mb: 3072, forwards: [], send_only: false, enabled: true } : L.ml.boxes[i], own = L.can('mail');
    const q = QUOTAS.some(x => x[0] === b.quota_mb) ? QUOTAS : QUOTAS.concat([[b.quota_mb, gb(b.quota_mb)]]);
    const host = 'mail.' + (nw ? D : b.address.split('@')[1]);
    dialog(nw ? 'Новый ящик' : esc(b.address), nw ? 'Пароль покажется один раз; потом его можно только сменить.' : '', `
      <div class="fld"><label for="mb1">Адрес</label><div style="display:flex;align-items:center;gap:6px"><input id="mb1" class="mono" value="${esc(b.address.split('@')[0])}" placeholder="name" ${nw ? '' : 'readonly'} style="flex:1 1 auto"><span class="mono mute">@${esc(nw ? D : b.address.split('@')[1])}</span></div></div>
      <div class="fld"><label for="mb2">Владелец</label><select id="mb2">${(L.ml.users || []).map(u => `<option value="${esc(u)}" ${u === b.owner ? 'selected' : ''}>${esc(u)}</option>`).join('')}<option value="" ${b.owner ? '' : 'selected'}>— без пользователя панели</option></select></div>
      <div><div class="fld"><label for="mb3">Пароль</label><input id="mb3" type="password" autocomplete="new-password" placeholder="${nw ? '' : 'не менять'}" data-pw-min="9" ${nw ? '' : 'data-pw-optional'}></div><button class="btn sm" type="button" style="margin-top:10px" onclick="LIVE.genPw('mb3')">Сгенерировать</button></div>
      <div class="fld"><label for="mb4">Объём ящика</label><select id="mb4">${q.map(([v, l]) => `<option value="${v}" ${v === b.quota_mb ? 'selected' : ''}>${l}</option>`).join('')}</select></div>
      <div class="fld"><label for="mb5">Пересылать копии на</label><input id="mb5" class="mono" value="${esc((b.forwards || []).join(', '))}" placeholder="адрес, через запятую"></div>
      <label class="chk"><input id="mb6" type="checkbox" ${b.send_only ? 'checked' : ''}>Только отправка — входящие не принимать</label>
      <label class="chk"><input id="mb7" type="checkbox" ${b.enabled ? 'checked' : ''}>Ящик включён</label>
      ${nw ? '' : `<div class="dlg-sec">Настройка почтовой программы</div><dl class="kv"><div><dt>IMAP</dt><dd class="mono">${esc(host)}:993</dd></div><div><dt>SMTP</dt><dd class="mono">${esc(host)}:465 / 587</dd></div><div><dt>Логин</dt><dd class="mono">${esc(b.address)}</dd></div></dl>`}`,
      own ? `<button class="btn pri" type="button" onclick="LIVE.boxSave(${i})">${nw ? 'Создать' : 'Сохранить'}</button>${!nw && b.enabled && (L.ml.web_hosts || []).includes(host) ? `<button class="btn" type="button" onclick="LIVE.mailLogin(${esc(JSON.stringify(b.address))})">Войти в веб-почту</button>` : ''}<button class="btn" type="button" onclick="closeDlg()">Отмена</button>${nw ? '' : `<button class="icb del" type="button" aria-label="Удалить ящик" style="margin-left:auto" onclick="LIVE.boxDel(${i})">${ic('i-trash')}</button>`}` : `<button class="btn" type="button" onclick="closeDlg()">Закрыть</button>`);
  };
  // Open a blank tab first so the popup blocker does not swallow it after
  // the API round-trip; the helper then mints a short-lived Roundcube URL.
  L.mailLogin = once(async addr => {
    const w = window.open('', '_blank');
    toast('Открываю веб-почту…');
    try {
      const r = await api('POST', '/api/mail/webmail', { address: addr });
      if (!r.url) throw new Error('Веб-почта недоступна');
      if (w) w.location.replace(r.url); else window.location.href = r.url;
    } catch (e) { if (w) w.close(); toast(e.message); }
  });
  // A mailbox password cannot be shown later, so after a create or a password
  // change the page shows the one it just sent, once, with the client settings.
  L.boxSave = async i => {
    if (!pwCheck($('#dlgRoot'), true)) { toast('Проверьте пароль'); return; }
    const nw = i < 0, address = nw ? $('#mb1').value.trim().toLowerCase() + '@' + L.mlDom : L.ml.boxes[i].address, password = $('#mb3').value;
    const body = { address, owner: $('#mb2').value, password, quota_mb: +$('#mb4').value, forwards: addrs($('#mb5').value), send_only: $('#mb6').checked, enabled: $('#mb7').checked };
    toast('Сохраняю…');
    try { L.ml = await api('POST', '/api/mail/box', body); } catch (e) { toast(e.message); await loadMail(); render(); return; }
    render();
    const host = 'mail.' + address.split('@')[1];
    if (nw || password) dialog(nw ? `Ящик ${esc(address)} создан` : `Пароль ${esc(address)} изменён`, 'Пароль показан один раз — передайте его владельцу ящика.', `<dl class="kv"><div><dt>Логин</dt><dd class="mono">${esc(address)}</dd></div><div><dt>Пароль</dt><dd class="mono" id="mbpw">${esc(password)}</dd></div><div><dt>IMAP</dt><dd class="mono">${esc(host)}:993</dd></div><div><dt>SMTP</dt><dd class="mono">${esc(host)}:465 / 587</dd></div></dl>`,
      `<button class="btn pri" type="button" onclick="closeDlg()">Готово</button><button class="btn" type="button" onclick="navigator.clipboard.writeText($('#mbpw').textContent).then(()=>toast('Пароль скопирован'))">Скопировать пароль</button>`);
    else { closeDlg(); toast('Ящик сохранён'); }
  };
  L.boxDel = i => { const a = L.ml.boxes[i].address; dialog(`Удалить ящик ${esc(a)}?`, 'Войти в него больше не получится; письма на этот адрес будут отклоняться.', '<label class="chk"><input id="mbd" type="checkbox">Удалить и письма с диска</label>',
    `<button class="btn danger" type="button" onclick="LIVE.boxDelGo(${i})">Удалить</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>`); };
  L.boxDelGo = i => mailPost('/api/mail/box', { address: L.ml.boxes[i].address, delete: true, drop_mail: $('#mbd').checked }, 'Ящик удалён');
  L.openAlias = i => {
    const nw = i < 0, a = nw ? { from: '', to: [] } : L.ml.aliases[i], own = L.can('mail'), d = nw ? L.mlDom : a.from.split('@')[1];
    dialog(nw ? 'Новый псевдоним' : esc(a.from), '', `<div class="fld"><label for="al1">Адрес</label><div style="display:flex;align-items:center;gap:6px"><input id="al1" class="mono" value="${esc(a.from.split('@')[0])}" placeholder="info" style="flex:1 1 auto"><span class="mono mute">@${esc(d)}</span></div></div>
      <div><div class="fld"><label for="al2">Куда доставлять</label><input id="al2" class="mono" value="${esc(a.to.join(', '))}"></div><div class="hint">Ящики этого сервера или внешние адреса, через запятую. Ящики из списка могут и отправлять письма с этого адреса.</div></div>`,
      own ? `<button class="btn pri" type="button" onclick="LIVE.aliasSave(${i})">${nw ? 'Добавить' : 'Сохранить'}</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>${nw ? '' : `<button class="icb del" type="button" aria-label="Удалить псевдоним" style="margin-left:auto" onclick="LIVE.aliasDel(${i})">${ic('i-trash')}</button>`}` : `<button class="btn" type="button" onclick="closeDlg()">Закрыть</button>`);
  };
  // "old" names the alias being edited, so a rename replaces it.
  L.aliasSave = i => {
    const old = i < 0 ? '' : L.ml.aliases[i].from, d = old ? old.split('@')[1] : L.mlDom;
    return mailPost('/api/mail/alias', { from: $('#al1').value.trim().toLowerCase() + '@' + d, to: addrs($('#al2').value), old }, 'Псевдоним сохранён');
  };
  L.aliasDel = i => mailPost('/api/mail/alias', { from: L.ml.aliases[i].from, to: [], delete: true }, 'Псевдоним удалён');

  /* ── System: the guard (fail2ban), backups, Linux accounts ── */
  // Three independent reads: Linux accounts, the guard and backups. Each part
  // keeps its own error, so one failing block does not hide the others.
  L.sy = null;
  async function loadSystem() {
    const [u, g, b] = await Promise.allSettled([api('GET', '/api/system/users'), api('GET', '/api/system/guard'), api('GET', '/api/system/backup')]);
    if (b.value) {
      for (const k of ['local', 'stores', 'runs']) b.value[k] ||= [];
    }
    L.sy = { users: u.value || null, uerr: u.reason && u.reason.message, guard: g.value || null, gerr: g.reason && g.reason.message, bk: b.value || null, berr: b.reason && b.reason.message };
  }
  const syRe = () => { if (S.route === 'system') render(); };
  const BANS = [[3600, '1 час'], [86400, '24 часа'], [604800, '7 дней'], [-1, 'навсегда']];
  const banT = s => (BANS.find(x => x[0] === s) || [0, s >= 86400 ? Math.round(s / 86400) + ' дн.' : Math.round(s / 3600) + ' ч'])[1];
  const leftT = until => {
    if (!until) return 'навсегда';
    const m = Math.max(0, (new Date(until) - Date.now()) / 60e3);
    return m < 60 ? Math.ceil(m) + ' мин' : m < 48 * 60 ? Math.round(m / 60) + ' ч' : Math.round(m / 1440) + ' дн.';
  };
  // Why an address is banned, from its fail2ban jail. loft-scan bans scanners
  // (the matched request is shown), loft-manual* are bans made in the panel.
  const JAIL = { 'loft-panel': 'перебор паролей панели', sshd: 'перебор паролей ssh', dovecot: 'перебор паролей почты', 'postfix-sasl': 'перебор паролей почты' };
  const banWhy = b => {
    if (b.jail === 'loft-scan') { const m = String(b.what || '').match(/"([A-Z]+) (\S+)/); return 'сканер' + (m ? ': ' + m[1] + ' ' + m[2] : ''); }
    if (String(b.jail).startsWith('loft-manual')) return 'вручную' + (b.reason ? ': ' + b.reason : '');
    return JAIL[b.jail] || b.jail;
  };
  const SCHED = { daily: 'ежедневно 04:00', weekly: 'по воскресеньям 04:00', off: 'не делать сами' };
  const PARTS = { node: 'Нода loft: настройки, сети, ключи участников', panel: 'Панель: пользователи, домены, каналы, почтовые настройки', mail: 'Почта: ящики и письма' };
  const SKIND = { s3: 'S3', sftp: 'SFTP', dir: 'Каталог' };
  const PNAME = { node: 'нода', panel: 'панель', mail: 'почта' };
  const RIGHTS = { '': 'без sudo', password: 'sudo — с паролем', nopasswd: 'sudo — без пароля' };
  const restorable = (B, r) => r.kind === 'backup' && r.ok && !r.job && !r.upload && !!r.name &&
    (B.local.some(f => f.name === r.name) || B.stores.some(s => s.id === r.store));
  const stLabel = (B, id) => { const s = B.stores.find(x => x.id === id); return s ? s.label.split(' · ')[0] + ' · ' + SKIND[s.kind] : id ? 'Хранилище удалено' : 'этот сервер'; };
  const whenT = t => { const d = new Date(t), now = new Date(), y = new Date(now - 864e5); const hm = d.toLocaleTimeString(LOC(), { hour: '2-digit', minute: '2-digit' }); return d.toDateString() === now.toDateString() ? 'сегодня ' + hm : d.toDateString() === y.toDateString() ? 'вчера ' + hm : d.toLocaleDateString(LOC(), { day: '2-digit', month: '2-digit' }) + ' ' + hm; };
  // How a Linux account can log in by ssh, given its keys, its password and
  // the server's sshd settings (password_auth, root_login).
  const entry = (u, U) => {
    if (u.locked) return pill('заблокирован', 'warn');
    if (u.root && U.root_login === 'no') return 'вход root запрещён';
    const k = u.keys.length, pw = U.password_auth && u.password && (!u.root || U.root_login === 'yes');
    return k && pw ? 'ключ и пароль' : k ? 'только ключ' : pw ? 'только пароль' : 'входа нет';
  };

  function systemView() {
    if (!L.can('system', 1)) return pageHead('Система', '') + `<div class="empty"><div class="empty-ic">${ic('i-gear', 28)}</div><b>Нет доступа</b><p>Вашей роли этот раздел не виден.</p></div>`;
    if (!L.sy) { loadSystem().then(syRe); return pageHead('Система', '') + '<p class="mute">Загружаю…</p>'; }
    const own = L.can('system');
    let o = pageHead('Система', 'Защита от сканеров и перебора паролей, резервные копии, учётные записи Linux.');
    const G = L.sy.guard;
    if (L.sy.gerr) o += blk('Защита', '', `<p class="mute">${esc(L.sy.gerr)}</p>`);
    else if (G && G.guard.installed) {
      const c = G.conf, gb = G.guard.banned;
      o += blk('Защита', 'Защитник блокирует адреса брандмауэром на всех портах. Белый список не блокируется никогда.',
        (G.guard.active !== 'active' ? `<div class="note" role="status"><span><b>Защитник не запущен.</b> <span class="mute">Состояние службы fail2ban: ${esc(G.guard.active || 'неизвестно')}. Включите её в «Пакетах».</span></span></div>` : '') +
        `<div class="card" style="margin-bottom:16px"><dl class="kv" style="margin-bottom:16px"><div><dt>Блок после неудачных входов</dt><dd>${c.fails} за ${c.find_min} мин → ${banT(c.ban_sec)}</dd></div><div><dt>Блок сканеров</dt><dd>${c.scanners ? 'включён' : 'выключен'}</dd></div><div><dt>Белый список</dt><dd class="mono">${esc(c.allow.join(', ') || '—')}</dd></div><div><dt>Заблокировано сейчас</dt><dd class="num">${gb.length}</dd></div></dl>
        ${own ? `<div class="acts" style="margin:0"><button class="btn" type="button" onclick="LIVE.openGuard()">Настроить</button><button class="btn" type="button" onclick="LIVE.openBlock()">Заблокировать адрес</button></div>` : ''}</div>` +
        table(['Адрес', 'Причина', 'Осталось', { t: '', r: 1 }], gb.map(b => `<tr><td class="mono">${esc(b.ip)}</td><td style="white-space:normal">${esc(banWhy(b))}</td><td>${leftT(b.until)}</td><td class="r">${own ? `<button class="btn sm" type="button" onclick="LIVE.unban('${esc(b.ip)}')">Снять</button>` : ''}</td></tr>`).join('') || `<tr><td colspan="4" class="mute">Сейчас никто не заблокирован.</td></tr>`));
    }
    o += backupBlock(own) + linuxBlock(own);
    return o;
  }

  // Backups: every copy is encrypted with a key from the recovery phrase,
  // which the panel does not keep; without a phrase no copies are made.
  // While a copy or restore runs (or a copy is still being carried to its
  // store) the block re-reads /api/system/backup every few seconds.
  function backupBlock(own) {
    const B = L.sy.bk;
    if (!B) return blk('Резервные копии', '', `<p class="mute">${esc(L.sy.berr || '')}</p>`);
    const parts = 'нода и участники, панель' + (B.mail && pkgOn('Почтовый сервер') ? ', почта' : '');
    const J = B.job && B.job.state === 'running' ? B.job : null;
    let h = '';
    const paused = !B.key && B.schedule !== 'off';
    if (!B.key) h += `<div class="note" role="status"><span><b>Фраза восстановления не задана.</b> <span class="mute">Без неё копии не делаются: ею шифруется каждая копия.</span></span>${own ? `<span class="note-acts"><button class="btn sm" type="button" onclick="LIVE.newPhrase()">Задать фразу</button></span>` : ''}</div>`;
    if (J) h += `<div class="note" role="status"><span><b>${J.kind === 'restore' ? 'Идёт восстановление' : 'Делается копия'}…</b> <span class="mute">${esc({ archive: 'архив и шифрование', store: 'копирование в каталог', open: 'проверка фразы', unpack: 'распаковка и проверка', before: 'копия текущего состояния', swap: 'замена данных', start: 'запуск служб' }[J.now] || '')}</span></span></div>`;
    h += `<div class="card" style="margin-bottom:16px"><dl class="kv" style="margin-bottom:16px"><div><dt>Расписание</dt><dd>${paused ? pill('Приостановлено до создания фразы', 'warn') + '<span class="sub">' + SCHED[B.schedule] + '</span>' : SCHED[B.schedule]}</dd></div><div><dt>На сервере</dt><dd>2 последние копии</dd></div>${B.store ? `<div><dt>В хранилище</dt><dd>${B.keep} ${plural(B.keep, 'копию', 'копии', 'копий')}</dd></div>` : ''}<div><dt>Куда</dt><dd>${esc(B.store ? stLabel(B, B.store) : 'только на этом сервере')}</dd></div><div><dt>Что входит</dt><dd>${parts}</dd></div><div><dt>Фраза восстановления</dt><dd>${B.key ? 'задана ' + new Date(B.key.set).toLocaleDateString(LOC()) : pill('не задана', 'warn')}</dd></div></dl>
      ${own ? `<div class="acts" style="margin:0"><button class="btn pri" type="button" ${B.key && !J ? '' : 'disabled'} onclick="LIVE.backupNow()">Сделать сейчас</button><button class="btn" type="button" ${J ? 'disabled' : ''} onclick="LIVE.openRestore('')">Восстановить…</button><button class="btn" type="button" onclick="LIVE.openBackupCfg()">Настроить</button><button class="btn" type="button" onclick="LIVE.openStores()">Хранилища</button></div>` : ''}</div>`;
    const res = r => r.job ? pill('идёт…', 'busy') : r.upload ? pill('переносится в хранилище…', 'busy') : r.ok ? pill(r.kind === 'restore' ? 'восстановлено' : 'успешно', 'ok') : pill('ошибка: ' + esc(ru(r.error || '')), 'warn');
    const action = r => {
      if (!own || J || r.job || r.upload || r.kind !== 'backup') return '';
      if (restorable(B, r)) return `<button class="btn sm" type="button" onclick="LIVE.openRestore('${r.id}')">Восстановить</button>`;
      if (!r.ok && r.name && B.local.some(f => f.name === r.name) && B.stores.some(s => s.id === r.store && s.kind !== 'dir')) {
        return `<button class="btn sm" type="button" onclick="LIVE.retryBackup('${r.id}')">Повторить</button>`;
      }
      return '';
    };
    h += table(['Когда', 'Размер', 'Куда', 'Итог', { t: '', r: 1 }], B.runs.map(r => `<tr><td>${whenT(r.at)}</td><td class="num">${r.size ? bytes(r.size) : '—'}</td><td>${r.kind === 'restore' ? 'восстановление · ' + (r.parts || []).map(p => PNAME[p] || esc(p)).join(', ') : esc(stLabel(B, r.store)) + '<span class="sub">' + (r.parts || []).map(p => PNAME[p] || esc(p)).join(', ') + '</span>'}</td><td style="white-space:normal">${res(r)}${r.kind === 'backup' && r.ok && !r.upload && !restorable(B,r) ? '<span class="sub">Файл недоступен</span>' : ''}</td><td class="r">${action(r)}</td></tr>`).join('') || `<tr><td colspan="5" class="mute">Копий ещё не было.</td></tr>`);
    if (J && !L.syPoll) { L.syPoll = 1; setTimeout(async () => { L.syPoll = 0; await loadSystem(); syRe(); }, 3000); }
    else if (!J && B.runs.some(r => r.job || r.upload) && !L.syPoll) { L.syPoll = 1; setTimeout(async () => { L.syPoll = 0; await loadSystem(); syRe(); }, 4000); }
    return blk('Резервные копии', 'Нода и участники сети, панель, почта. Копия шифруется ключом фразы восстановления: без фразы её не открыть даже на этом сервере.', h);
  }

  function linuxBlock(own) {
    const U = L.sy.users;
    if (!U) return blk('Учётные записи Linux', '', `<p class="mute">${esc(L.sy.uerr || '')}</p>`);
    return blk('Учётные записи Linux', U.password_auth ? 'Пользователи самого сервера для входа по ssh. Вход по паролю в ssh на сервере включён — безопаснее оставить только ключи (PasswordAuthentication no в настройках sshd).' : 'Пользователи самого сервера для входа по ssh. Вход по паролю в ssh на сервере выключен: только ключи.',
      (own ? `<div class="acts"><button class="btn" type="button" onclick="LIVE.openLinux(-1)">${ic('i-plus')}Добавить</button></div>` : '') +
      table(['Логин', 'Права', 'Вход', 'SSH-ключей'], U.users.map((u, i) => `<tr class="click" onclick="LIVE.openLinux(${i})"><td><b>${esc(u.login)}</b></td><td>${u.root ? 'администратор' : RIGHTS[u.sudo]}</td><td>${entry(u, U)}</td><td class="num">${u.keys.length}</td></tr>`).join('')));
  }

  /* guard */
  // The guard is fail2ban with the panel's own rules: ban after N failed
  // logins in M minutes, ban scanners at once, never ban the allowed list.
  // The dialog tells whether the user's own address (guard.you) is allowed,
  // so they do not lock themselves out.
  L.openGuard = () => {
    const c = L.sy.guard.conf, you = L.sy.guard.you;
    const bans = BANS.some(x => x[0] === c.ban_sec) ? BANS : BANS.concat([[c.ban_sec, banT(c.ban_sec)]]);
    dialog('Настройки защитника', '', `
      <div class="fgrid" style="grid-template-columns:1fr 1fr"><div class="fld"><label for="g1">Неудачных входов</label><input id="g1" class="num" value="${c.fails}"></div><div class="fld"><label for="g2">За, минут</label><input id="g2" class="num" value="${c.find_min}"></div></div>
      <div class="fld"><label for="g3">Блокировать на</label><select id="g3">${bans.map(([v, l]) => `<option value="${v}" ${v === c.ban_sec ? 'selected' : ''}>${l}</option>`).join('')}</select></div>
      <label class="chk"><input id="g5" type="checkbox" ${c.scanners ? 'checked' : ''}><span>Блокировать сканеры<span class="hint" style="display:block;margin:0">Запросы к /wp-login.php, /.env, /phpmyadmin и подобному — сразу, с первого раза.</span></span></label>
      <label class="chk"><input id="g6" type="checkbox" ${c.logins ? 'checked' : ''}>Считать и входы в почту и ssh</label>
      <div><div class="fld"><label for="g4">Белый список</label><textarea id="g4" class="mono ta" rows="3">${esc(c.allow.join('\n'))}</textarea></div><div class="hint" id="g4h"></div></div>`,
      `<button class="btn pri" type="button" onclick="LIVE.guardSave()">Сохранить</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>`);
    const hint = () => { const inList = $('#g4').value.split(/\s+/).filter(Boolean).some(a => ipIn(you, a)); $('#g4h').textContent = `По адресу или подсети в строке. Ваш текущий адрес ${you} ${inList ? 'сюда попадает' : 'сюда не попадает'}.`; };
    $('#g4').addEventListener('input', hint); hint();
  };
  // ipIn: is IPv4/IPv6 address a in the address or subnet n (IPv4 subnets only; IPv6 by exact address)
  const ipIn = (a, n) => {
    if (!n.includes('/')) return a === n;
    const [net, bits] = n.split('/'), v4 = s => s.split('.').reduce((x, o) => x * 256 + (+o), 0);
    if (!a.includes('.') || !net.includes('.')) return false;
    const m = bits >= 32 ? 0 : 2 ** (32 - bits);
    return m ? Math.floor(v4(a) / m) === Math.floor(v4(net) / m) : v4(a) === v4(net);
  };
  L.guardSave = async () => {
    const body = { fails: parseInt($('#g1').value, 10) || 0, find_min: parseInt($('#g2').value, 10) || 0, ban_sec: +$('#g3').value, scanners: $('#g5').checked, logins: $('#g6').checked, allow: $('#g4').value.split(/\s+/).filter(Boolean) };
    try { L.sy.guard = await api('POST', '/api/system/guard', body); closeDlg(); toast('Настройки защитника сохранены'); } catch (e) { toast(e.message); return; }
    render();
  };
  L.openBlock = () => dialog('Заблокировать адрес', 'Свой адрес, петлю и адреса из белого списка заблокировать нельзя.', `<div class="fld"><label for="b1">Адрес или подсеть</label><input id="b1" class="mono" placeholder="203.0.113.0/24"></div>
      <div class="fld"><label for="b2">На сколько</label><select id="b2"><option value="86400">24 часа</option><option value="604800">7 дней</option><option value="-1">навсегда</option></select></div>
      <div class="fld"><label for="b3">Причина</label><input id="b3" placeholder="для журнала" maxlength="200"></div>`,
    `<button class="btn pri" type="button" onclick="LIVE.banGo()">Заблокировать</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>`);
  L.banGo = async () => {
    const ip = $('#b1').value.trim();
    try { L.sy.guard = await api('POST', '/api/system/guard/ban', { ip, sec: +$('#b2').value, reason: $('#b3').value.trim() }); closeDlg(); toast(ip + ' заблокирован'); } catch (e) { toast(e.message); return; }
    render();
  };
  L.unban = async ip => {
    try { L.sy.guard = await api('POST', '/api/system/guard/unban', { ip }); toast(ip + ' разблокирован'); } catch (e) { toast(e.message); }
    render();
  };

  /* backups */
  L.backupNow = once(async () => {
    try { await api('POST', '/api/system/backup/run', {}); toast('Копия делается: займёт пару минут'); } catch (e) { toast(e.message); }
    await loadSystem(); render();
  });
  L.retryBackup = once(async id => {
    try { await api('POST', '/api/system/backup/retry', { id }); }
    catch (e) { toast(e.message); }
    await loadSystem(); syRe();
  });
  L.newPhrase = () => dialog('Новая фраза восстановления', L.sy.bk.key ? 'Новая фраза действует для следующих копий. Старые копии открываются только старой фразой — её не выбрасывайте.' : 'Ею шифруется каждая копия. Панель её не хранит: без неё копии не открыть даже на этом сервере.', '',
    `<button class="btn pri" type="button" onclick="LIVE.phraseGo()">Создать фразу</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>`);
  // The server makes the phrase and returns it once; it is shown here and
  // cannot be read again.
  L.phraseGo = once(async () => {
    const first = !L.sy.bk.key;
    let r;
    try { r = await api('POST', '/api/system/backup/phrase', {}); } catch (e) { toast(e.message); return; }
    L.reSys();
    dialog('Фраза восстановления', 'Запишите её не на этом сервере. Панель её не хранит и больше не покажет: без неё копии не открыть.', `<div class="uri" id="bkph" style="font-size:18px;letter-spacing:.04em">${esc(r.phrase)}</div><div class="acts" style="margin:0"><button class="btn sm" type="button" onclick="navigator.clipboard.writeText($('#bkph').textContent).then(()=>toast('Фраза скопирована'))">Скопировать</button></div>`,
      `${first ? '<button class="btn pri" type="button" onclick="closeDlg();LIVE.backupNow()">Я сохранил фразу. Создать первую копию</button>' : ''}<button class="btn" type="button" onclick="closeDlg()">Записал</button>`);
  });
  L.reSys = async () => { await loadSystem(); render(); };
  L.openBackupCfg = () => {
    const B = L.sy.bk, mailOn = pkgOn('Почтовый сервер');
    dialog('Резервные копии', '', `
      ${!B.key ? '<p class="hint" style="margin:0">Расписание начнёт действовать после создания фразы восстановления.</p>' : ''}
      <div class="fld"><label for="k1">Расписание</label><select id="k1">${Object.entries(SCHED).map(([k, v]) => `<option value="${k}" ${k === B.schedule ? 'selected' : ''}>${v}</option>`).join('')}</select></div>
      <div class="fld"><label for="k2">Копий в хранилище</label><input id="k2" class="num" value="${B.keep}" ${B.store ? '' : 'disabled'}></div>
      <div><div class="fld"><label for="k3">Куда</label><select id="k3" onchange="document.getElementById('k2').disabled=!this.value">${B.stores.map(s => `<option value="${s.id}" ${s.id === B.store ? 'selected' : ''}>${esc(stLabel(B, s.id))}</option>`).join('')}<option value="" ${B.store ? '' : 'selected'}>только на этом сервере</option></select></div><div class="hint">На сервере всегда лежат две последние копии — для быстрого восстановления.</div></div>
      <div class="dlg-sec">Что входит</div>
      <label class="chk"><input type="checkbox" checked disabled>${PARTS.node}</label>
      <label class="chk"><input type="checkbox" checked disabled>${PARTS.panel}</label>
      ${mailOn ? `<label class="chk"><input id="k4" type="checkbox" ${B.mail ? 'checked' : ''}>${PARTS.mail}</label>` : ''}
      <div class="dlg-sec">Фраза восстановления</div>
      <p class="hint" style="margin:0">${B.key ? `Задана ${new Date(B.key.set).toLocaleDateString(LOC())}. Если её потерять, старые копии не открыть. Новая фраза действует для следующих копий.` : 'Не задана — копии не делаются.'}</p>
      <button class="btn sm" type="button" style="align-self:flex-start" onclick="LIVE.newPhrase()">${B.key ? 'Задать новую фразу…' : 'Задать фразу…'}</button>`,
      `<button class="btn pri" type="button" onclick="LIVE.backupCfgSave()">Сохранить</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>`);
  };
  L.backupCfgSave = async () => {
    const body = { schedule: $('#k1').value, keep: parseInt($('#k2').value, 10) || 0, store: $('#k3').value, mail: $('#k4') ? $('#k4').checked : L.sy.bk.mail };
    try { await api('POST', '/api/system/backup/settings', body); closeDlg(); toast(!L.sy.bk.key && body.schedule !== 'off' ? 'Расписание начнёт действовать после создания фразы восстановления.' : 'Настройки копий сохранены'); } catch (e) { toast(e.message); return; }
    await loadSystem(); render();
  };
  // Backup stores: S3-compatible, SFTP (the server logs in with its own ssh
  // key, shown here to put into authorized_keys) or a directory on the server.
  L.openStores = () => {
    const B = L.sy.bk;
    dialog('Хранилища копий', '', `<div class="pp-list">${B.stores.map(s => `<div class="pp" style="cursor:default"><span class="pp-t"><b>${esc(s.label.split(' · ')[0])} <span class="mute" style="font-weight:400">· ${SKIND[s.kind]}</span></b><span class="mono hint" style="margin:2px 0 0;overflow-wrap:anywhere">${esc(s.kind === 'dir' ? s.dir : s.label)}</span></span><button class="icb del" type="button" aria-label="Удалить хранилище" onclick="LIVE.storeDel('${s.id}')">${ic('i-trash')}</button></div>`).join('') || '<p class="mute" style="margin:0">Хранилищ нет: копии лежат только на этом сервере.</p>'}</div>` + `
      <div class="dlg-sec">Добавить</div>
      <div class="fld"><label for="st0">Тип</label><select id="st0" onchange="['s3','sftp','dir'].forEach(k=>$('#st_'+k).hidden=k!==this.value)"><option value="s3">S3-совместимое</option><option value="sftp">SFTP</option><option value="dir">Каталог на сервере</option></select></div>
      <div id="st_s3" style="display:flex;flex-direction:column;gap:18px"><div class="fld"><label for="sa1">Адрес (endpoint)</label><input id="sa1" class="mono" placeholder="https://s3.example-cloud.com"></div><div class="fld"><label for="sa2">Бакет и путь</label><input id="sa2" class="mono" placeholder="backup-bucket/loft"></div><div class="fld"><label for="sa3">Ключ доступа</label><input id="sa3" class="mono" autocomplete="off"></div><div class="fld"><label for="sa4">Секретный ключ</label><input id="sa4" class="mono" type="password" autocomplete="off"></div></div>
      <div id="st_sftp" hidden style="display:flex;flex-direction:column;gap:18px"><div class="fld"><label for="sb1">Сервер и порт</label><input id="sb1" class="mono" placeholder="backup.example.org:22"></div><div class="fld"><label for="sb2">Пользователь</label><input id="sb2" autocomplete="off"></div><div class="fld"><label for="sb3">Каталог</label><input id="sb3" class="mono" placeholder="/srv/backups/loft"></div><div><div class="hint">Вход по ключу сервера — добавьте его в authorized_keys на той стороне. Ключ хоста запоминается при первой проверке.</div><div class="uri">${esc(B.ssh_key)}</div></div></div>
      <div id="st_dir" hidden><div class="fld"><label for="sc1">Каталог</label><input id="sc1" class="mono" value="/var/backups/loft"></div><div class="hint">Копия на том же диске не спасёт при потере сервера.</div></div>
      <button class="btn sm" type="button" style="align-self:flex-start" onclick="LIVE.storeGo(true)">Проверить доступ</button>`,
      `<button class="btn pri" type="button" onclick="LIVE.storeGo(false)">Добавить</button><button class="btn" type="button" onclick="closeDlg()">Закрыть</button>`);
  };
  // test=true only checks access (the server writes and deletes a probe file);
  // test=false adds the store.
  L.storeGo = once(async test => {
    const k = $('#st0').value, body = { kind: k, test };
    if (k === 's3') Object.assign(body, { endpoint: $('#sa1').value, bucket: $('#sa2').value, access_key: $('#sa3').value, secret_key: $('#sa4').value });
    if (k === 'sftp') Object.assign(body, { host: $('#sb1').value, user: $('#sb2').value, dir: $('#sb3').value });
    if (k === 'dir') body.dir = $('#sc1').value;
    toast('Проверяю доступ…');
    try { await api('POST', '/api/system/backup/store', body); } catch (e) { toast(e.message); return; }
    if (test) { toast('Доступ есть: проба записана и удалена'); return; }
    toast('Хранилище добавлено'); await loadSystem(); if (L.me) L.openStores(); render();
  });
  L.storeDel = async id => {
    try { await api('POST', '/api/system/backup/store', { id, kind: 'dir', delete: true }); toast('Хранилище удалено'); } catch (e) { toast(e.message); }
    await loadSystem(); if (L.me) L.openStores(); render();
  };
  // Restore from: a finished copy from the list, a "before restore" copy the
  // panel made on this server, or a file uploaded from this computer.
  L.openRestore = runId => {
    const B = L.sy.bk;
    const runs = B.runs.filter(r => restorable(B, r));
    const pre = B.local.filter(f => f.name.endsWith('-before-restore.lpbak'));
    const opt = runs.map(r => `<option value="run:${r.id}" ${r.id === runId ? 'selected' : ''}>${whenT(r.at)} · ${bytes(r.size)} · ${esc(stLabel(B, r.store))}</option>`).join('') +
      pre.map(f => `<option value="local:${esc(f.name)}">${whenT(f.at)} · ${bytes(f.size)} · перед восстановлением</option>`).join('') + '<option value="file">Из файла…</option>';
    dialog('Восстановить из копии', 'Текущие данные выбранных частей будут заменены. Перед восстановлением панель сама сделает копию текущего состояния.', `
      <div class="fld"><label for="rs1">Копия</label><select id="rs1" onchange="LIVE.rsPick()">${opt}</select></div>
      <div id="rsf" ${runs.length || pre.length ? 'hidden' : ''}><div class="fld"><label for="rs3">Файл копии</label><input id="rs3" type="file" accept=".lpbak"></div></div>
      <div class="dlg-sec">Что восстановить</div>
      ${Object.entries(PARTS).map(([k, t]) => `<label class="chk"><input type="checkbox" data-rp="${k}" ${k !== 'mail' ? 'checked' : ''}>${t}</label>`).join('')}
      <div class="fld"><label for="rs2">Фраза восстановления</label><input id="rs2" type="password" autocomplete="off"></div>`,
      `<button class="btn danger" type="button" onclick="LIVE.restoreGo()">Восстановить</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>`);
    L.rsPick();
  };
  // Only the parts the chosen copy holds can be restored.
  L.rsPick = () => {
    const v = $('#rs1').value, run = L.sy.bk.runs.find(r => 'run:' + r.id === v);
    $('#rsf').hidden = v !== 'file';
    document.querySelectorAll('[data-rp]').forEach(i => {
      const has = !run || (run.parts || []).includes(i.dataset.rp);
      i.closest('label').hidden = !has;
      if (!has) i.checked = false;
    });
  };
  // waitJob follows the helper's job through a panel restart (a restore
  // of the panel restarts it): failed polls are retried for 15 minutes.
  // It uses fetch directly, not api(): a 401 comes back as {relogin: true}
  // for the caller to handle instead of jumping to the sign-in page.
  async function waitJob(id) {
    const until = Date.now() + 900e3;
    while (Date.now() < until) {
      await sleep(2000);
      let j;
      try { const r = await fetch('/api/system/backup/job', { credentials: 'same-origin' }); if (r.status === 401) return { relogin: true }; if (!r.ok) continue; j = await r.json(); } catch (e) { continue; }
      if (j.id !== id) return { state: 'error', error: 'Итог восстановления неизвестен. Проверьте историю копий.' };
      if (j.state !== 'running') return j;
    }
    return { state: 'error', error: 'Сервер долго не отвечает — обновите страницу' };
  }
  // A panel restart invalidates the login. Only the matching job can confirm success.
  async function restoreResult(id) {
    const end = await waitJob(id);
    if (end.relogin) {
      toast('Войдите снова для проверки восстановления');
      await sleep(1200); location.reload(); return false;
    }
    try { sessionStorage.removeItem('restoreJob'); } catch {}
    if (end.state === 'done') { toast('Восстановлено'); return true; }
    dialog('Восстановление не удалось', '',
      `<div style="white-space:pre-wrap;overflow-wrap:anywhere">${esc(ru(end.error || 'Итог восстановления неизвестен. Проверьте историю копий.'))}</div>`,
      '<button class="btn" type="button" onclick="closeDlg()">Закрыть</button>');
    return false;
  }
  async function resumeRestore() {
    let id;
    try { id = sessionStorage.getItem('restoreJob'); } catch {}
    if (id) { await restoreResult(id); await loadSystem(); syRe(); }
  }
  // restoreGo first gets the copy onto this server: an uploaded file goes to
  // /api/system/backup/upload as raw bytes, a copy kept only in a remote store
  // is fetched (/api/system/backup/fetch, maybe as a job). Then the restore
  // job starts. A restore that included the panel reloads the page.
  L.restoreGo = async () => {
    const B = L.sy.bk, src = $('#rs1').value, phrase = $('#rs2').value, parts = [...document.querySelectorAll('[data-rp]')].filter(i => i.checked).map(i => i.dataset.rp);
    if (!parts.length) { toast('Выберите, что восстановить'); return; }
    if (!phrase.trim()) { toast('Введите фразу восстановления'); return; }
    let file = '';
    try {
      if (src === 'file') {
        const f = $('#rs3').files[0];
        if (!f) { toast('Выберите файл копии'); return; }
        toast('Загружаю копию…');
        const r = await fetch('/api/system/backup/upload', { method: 'POST', credentials: 'same-origin', headers: { 'X-CSRF-Token': L.csrf, 'Content-Type': 'application/octet-stream' }, body: f });
        const j = await r.json().catch(() => ({}));
        if (!r.ok) throw new Error(ru(j.error || 'HTTP ' + r.status));
        file = j.file;
      } else if (src.startsWith('local:')) file = src.slice(6);
      else {
        const run = B.runs.find(r => 'run:' + r.id === src);
        if (B.local.some(f => f.name === run.name)) file = run.name;
        else {
          toast('Забираю копию из хранилища…');
          const r = await api('POST', '/api/system/backup/fetch', { store: run.store, name: run.name });
          file = r.file || (await waitPanelJob(r.job)).file;
        }
      }
      closeDlg();
      const j = await api('POST', '/api/system/backup/restore', { file, parts, phrase });
      try { sessionStorage.setItem('restoreJob', j.id); } catch {}
      toast('Восстановление запущено');
      await loadSystem(); render();
      if (await restoreResult(j.id) && parts.includes('panel')) { await sleep(1200); location.reload(); return; }
    } catch (e) { toast(e.message); }
    await loadSystem(); render();
  };
  // Waits for a job of the panel itself (/api/jobs/<id>), with no retry on
  // errors: unlike waitJob, nothing restarts during it.
  async function waitPanelJob(id) {
    for (;;) {
      await sleep(1500);
      const j = await api('GET', '/api/jobs/' + id);
      if (j.state === 'done') return j.result || {};
      if (j.state === 'error') throw new Error(ru(j.error));
    }
  }

  /* Linux accounts */
  // Accounts of the server itself (ssh users), not panel users. root can only
  // have its ssh keys changed here; the server refuses any change that would
  // leave no account able to log in by key and become root.
  L.openLinux = i => {
    const U = L.sy.users, nw = i < 0, u = nw ? { login: '', sudo: '', keys: [], locked: false } : U.users[i], root = !!u.root, own = L.can('system');
    dialog(nw ? 'Новая учётная запись' : 'Учётная запись ' + esc(u.login), root ? 'Учётная запись root: удалить, заблокировать и сменить ей права или пароль здесь нельзя — только ключи.' : '', `
      <div class="fld"><label for="lx1">Логин</label><input id="lx1" class="mono" value="${esc(u.login)}" ${nw ? '' : 'readonly'} placeholder="deploy" maxlength="31"></div>
      ${root ? '' : `<div class="fld"><label for="lx2">Права</label><select id="lx2">${Object.entries(RIGHTS).map(([k, v]) => `<option value="${k}" ${k === u.sudo ? 'selected' : ''}>${v}</option>`).join('')}</select></div>
      <div><div class="fld"><label for="lx4">Пароль</label><input id="lx4" type="password" autocomplete="new-password" placeholder="${nw ? 'необязательно' : u.password ? 'не менять' : 'не задан'}" data-pw-min="9" data-pw-optional></div><button class="btn sm" type="button" style="margin-top:10px" onclick="LIVE.genPw('lx4')">Сгенерировать</button><div class="hint">${U.password_auth ? 'Нужен для sudo с паролем. Вход по паролю в ssh на сервере включён — с ним можно войти и по ssh.' : 'Нужен для sudo с паролем. В ssh пароль не действует — вход только по ключу.'}</div></div>`}
      <div><div class="fld"><label for="lx3">SSH-ключи</label><textarea id="lx3" class="mono ta" rows="4" placeholder="ssh-ed25519 AAAA… по ключу в строке">${esc(u.keys.join('\n'))}</textarea></div><div class="hint">Панель не даст оставить сервер без учётки, которая входит по ключу и может стать root.</div></div>
      ${root || nw ? '' : `<label class="chk"><input id="lx5" type="checkbox" ${u.locked ? 'checked' : ''}>Временно заблокировать вход</label>`}`,
      own ? `<button class="btn pri" type="button" onclick="LIVE.linuxSave(${i})">${nw ? 'Создать' : 'Сохранить'}</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>${nw || root ? '' : `<button class="icb del" type="button" aria-label="Удалить учётку" style="margin-left:auto" onclick="LIVE.linuxDel(${i})">${ic('i-trash')}</button>`}` : `<button class="btn" type="button" onclick="closeDlg()">Закрыть</button>`);
  };
  L.linuxSave = async i => {
    if (!pwCheck($('#dlgRoot'), true)) { toast('Проверьте пароль'); return; }
    const nw = i < 0, u = nw ? {} : L.sy.users.users[i];
    const password = $('#lx4') ? $('#lx4').value : '';
    const body = { login: nw ? $('#lx1').value.trim() : u.login, new: nw, sudo: $('#lx2') ? $('#lx2').value : '', keys: $('#lx3').value.split('\n').map(x => x.trim()).filter(Boolean), password, lock: $('#lx5') ? $('#lx5').checked : false };
    try { L.sy.users = await api('POST', '/api/system/user', body); } catch (e) { toast(e.message); return; }
    closeDlg(); render();
    if (password) dialog('Пароль ' + esc(body.login), 'Показан один раз — передайте его владельцу учётной записи.', `<div class="uri" id="lxpw">${esc(password)}</div>`, `<button class="btn pri" type="button" onclick="closeDlg()">Готово</button><button class="btn" type="button" onclick="navigator.clipboard.writeText($('#lxpw').textContent).then(()=>toast('Пароль скопирован'))">Скопировать пароль</button>`);
    else toast(nw ? 'Учётная запись создана' : 'Учётная запись сохранена');
  };
  L.linuxDel = i => { const l = L.sy.users.users[i].login; dialog(`Удалить учётную запись ${esc(l)}?`, 'Войти на сервер под ней больше не получится.', '<label class="chk"><input id="lxd" type="checkbox">Удалить и домашний каталог</label>',
    `<button class="btn danger" type="button" onclick="LIVE.linuxDelGo('${esc(l)}')">Удалить</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>`); };
  L.linuxDelGo = async login => {
    try { L.sy.users = await api('POST', '/api/system/user/delete', { login, home: $('#lxd').checked }); closeDlg(); toast('Учётная запись удалена'); } catch (e) { toast(e.message); return; }
    render();
  };

  /* ── Domains: zones, records, certificates, DNS providers ── */
  // /api/domains gives DNS providers (API tokens for Cloudflare, DigitalOcean,
  // Namecheap), zones and certificates. L.dz is the zone on screen and
  // L.dzRecs its records, read separately (with check=1 the server also
  // looks up whether records entered by hand are really in public DNS).
  L.dm = null; L.dz = null; L.dzRecs = null;
  const DNSK = { cloudflare: ['Cloudflare', 'API-токен с правом Zone.DNS — Edit'], digitalocean: ['DigitalOcean', 'API-токен с правом записи'], namecheap: ['Namecheap', 'API-ключ; IP этого сервера должен быть в белом списке API'], manual: ['Вручную', 'записи вносите у регистратора сами'] };
  const TTLS = [[0, 'авто'], [300, '5 минут'], [3600, '1 час'], [86400, '1 день']];
  const USE = { node: 'нода loft', panel: 'панель', mail: 'почта (SMTP, IMAP)', service: 'Переадресация' };
  async function loadDomains() {
    try { L.dm = await api('GET', '/api/domains'); } catch (e) { toast('Домены не прочитаны: ' + e.message); L.dm = L.dm || { providers: [], zones: [], certs: [] }; }
    if (!L.dz || !L.dm.zones.some(z => z.name === L.dz)) L.dz = (L.dm.zones[0] || {}).name || null;
    L.dzRecs = null;
  }
  async function loadRecords(check) {
    if (!L.dz) { L.dzRecs = []; return; }
    try { L.dzRecs = (await api('GET', '/api/domains/records?zone=' + encodeURIComponent(L.dz) + (check ? '&check=1' : ''))).records; } catch (e) { toast(e.message); L.dzRecs = []; }
  }
  const provName = id => { if (id === 'manual') return 'Вручную'; const p = (L.dm.providers || []).find(x => x.id === id); return p ? DNSK[p.kind][0] : '—'; };
  const dayLeft = t => Math.round((new Date(t) - Date.now()) / 86400e3);
  const isIPv4 = name => /^(?:[0-9]{1,3}[.]){3}[0-9]{1,3}$/.test(name);
  const untilCell = (t, name) => { if (!t) return '—'; const d = dayLeft(t); return (isIPv4(name) ? new Date(t) - Date.now() <= 36 * 3600000 : d < 30) ? pill(d < 0 ? 'истёк' : 'через ' + d + ' дн.', 'warn') : new Date(t).toLocaleDateString(LOC()); };
  // Does certificate c cover a name in zone z (a "*." name counts as its base)?
  const certIn = (c, z) => c.names.some(n => { n = n.replace(/^\*\./, ''); return n === z || n.endsWith('.' + z); });
  const certRows = l => l.map(c => `<tr class="click" onclick="LIVE.openCert('${c.id}')"><td class="mono" style="white-space:normal">${esc(c.names.join(', '))}</td><td>${esc(c.issuer || '—')}</td><td>${c.method === 'upload' ? 'загружен' : c.method.toUpperCase()}</td><td>${untilCell(c.until, c.names?.[0])}</td><td>${USE[c.use] || esc(c.use)}</td></tr>`).join('');
  const CERT_H = ['Имена', 'Издатель', 'Проверка', 'Действует до', 'Где используется'];
  // #domains lists zones and certificates; #domains/<zone> is the zone's own page.
  // (The mock's router puts the part after the slash into S.arg.)
  function domainsView() {
    if (!L.can('domains', 1)) return pageHead('Домены', '') + `<div class="empty"><div class="empty-ic">${ic('i-gear', 28)}</div><b>Нет доступа</b><p>Вашей роли этот раздел не виден.</p></div>`;
    if (!L.dm) { loadDomains().then(() => { if (S.route === 'domains') render(); }); return pageHead('Домены', '') + '<p class="mute">Загружаю…</p>'; }
    const own = L.can('domains');
    if (S.arg) return zoneView(own);
    return pageHead('Домены', 'Зоны, DNS-записи и сертификаты. Откройте зону, чтобы увидеть и править её записи.') +
      blk('Зоны', '', (own ? `<div class="acts"><button class="btn pri" type="button" onclick="LIVE.openZone('')">${ic('i-plus')}Добавить домен</button><button class="btn" type="button" onclick="LIVE.openProviders()">DNS-провайдеры</button></div>` : '') +
        table(['Зона', 'DNS', 'Записей', 'Регистрация до', { t: '', r: 1 }], L.dm.zones.map(z => `<tr class="click" onclick="go('domains/${esc(z.name)}')"><td class="mono"><b>${esc(z.name)}</b></td><td>${esc(provName(z.provider))}${z.provider === 'manual' ? '' : ' <span class="mute">· API</span>'}</td><td class="num">${z.records >= 0 ? z.records : '—'}</td><td class="num">${untilCell(z.reg_until)}</td><td class="r mute">${ic('i-next', 18)}</td></tr>`).join('') || `<tr><td colspan="5" class="mute">Зон нет. Добавьте домен, чтобы панель вела его записи.</td></tr>`)) +
      blk('Сертификаты', 'Сертификаты Let’s Encrypt продлеваются автоматически. Для доменов продление начинается за 30 дней, для IP за 72 часа до истечения срока.', (own ? `<div class="acts"><button class="btn" type="button" onclick="LIVE.openCert('')">${ic('i-plus')}Выпустить сертификат</button><button class="btn" type="button" onclick="LIVE.openPem()">Загрузить PEM</button></div>` : '') +
        table(CERT_H, certRows(L.dm.certs) || `<tr><td colspan="5" class="mute">Сертификатов нет. Сертификат ноды выпускается в мастере установки.</td></tr>`));
  }
  // One zone: its DNS provider, records (a dot marks records the panel made;
  // for a zone managed by hand a "check" column shows whether each record is
  // really published) and the certificates for names in the zone.
  function zoneView(own) {
    const Z = L.dm.zones.find(z => z.name === S.arg), back = `<a class="crumb" href="#domains">${ic('i-back', 18)}Домены</a>`;
    if (!Z) return back + pageHead(esc(S.arg), '') + `<div class="empty"><b>Такой зоны нет</b><p>Её удалили или адрес набран с ошибкой.</p></div>`;
    if (L.dz !== Z.name) { L.dz = Z.name; L.dzRecs = null; }
    if (!L.dzRecs) loadRecords().then(() => { if (S.route === 'domains' && S.arg === Z.name) render(); });
    const manual = Z.provider === 'manual', recs = L.dzRecs || [], types = [...new Set(recs.map(r => r.type))].sort();
    const zc = L.dm.certs.filter(c => certIn(c, Z.name));
    return back + pageHead(esc(Z.name), (manual ? 'DNS ведётся у регистратора вручную: панель покажет, какие записи внести, и проверит их.' : `DNS через ${esc(provName(Z.provider))}: панель сама создаёт и меняет записи.`) + (Z.reg_until ? ` Регистрация до ${new Date(Z.reg_until).toLocaleDateString(LOC())}.` : '')) +
      blk('Записи', '<span class="dot on"></span>создано панелью — обновится при смене IP',
        `<div class="acts">${own ? `<button class="btn pri" type="button" onclick="LIVE.openRec(-1)">${ic('i-plus')}Добавить запись</button>` : ''}${manual ? `<button class="btn" type="button" onclick="LIVE.checkRecs()">Проверить записи</button>` : ''}${own ? `<button class="btn" type="button" onclick="LIVE.openZone('${esc(Z.name)}')">Настройки зоны</button>` : ''}</div>` +
        (L.dzRecs ? (recs.length > 8 ? `<div class="netbar"><div class="fld" style="margin:0;flex:1;min-width:200px"><label for="rq">Поиск</label><input id="rq" placeholder="имя, тип или значение" oninput="LIVE.recFilter()"></div><div class="fld" style="margin:0;min-width:140px"><label for="rt">Тип</label><select id="rt" onchange="LIVE.recFilter()"><option value="">все</option>${types.map(t => `<option>${esc(t)}</option>`).join('')}</select></div></div>` : '') +
          table(['Имя', 'Тип', 'Значение', 'TTL'].concat(manual ? ['Проверка'] : []), recs.map((r, i) => `<tr class="click" data-t="${esc(r.type)}" data-q="${esc((r.name + ' ' + r.type + ' ' + r.value).toLowerCase())}" onclick="LIVE.openRec(${i})"><td class="mono">${r.ours ? '<span class="dot on"></span>' : '<span class="dot" style="visibility:hidden"></span>'}${esc(r.name)}</td><td class="mono">${esc(r.type)}</td><td class="mono" style="white-space:normal;overflow-wrap:anywhere;min-width:220px">${r.priority && ['MX', 'SRV'].includes(r.type) ? r.priority + ' ' : ''}${esc(r.value)}</td><td class="mute">${r.auto ? 'авто' : esc((TTLS.find(x => x[0] === (r.ttl || 0)) || [0, (r.ttl || 0) + ' с'])[1])}</td>${manual ? `<td>${r.check === 'ok' ? pill('есть', 'ok') : r.check === 'missing' ? pill('нет', 'warn') : r.check === 'differs' ? pill('другое значение', 'warn') : '<span class="mute">—</span>'}</td>` : ''}</tr>`).join('') || `<tr><td colspan="5" class="mute">Записей нет.</td></tr>`) : '<p class="mute">Загружаю записи…</p>')) +
      blk('Сертификаты зоны', '', (own ? `<div class="acts"><button class="btn" type="button" onclick="LIVE.openCert('', ['${esc(Z.name)}'])">${ic('i-plus')}Выпустить сертификат</button></div>` : '') +
        table(CERT_H, certRows(zc) || `<tr><td colspan="5" class="mute">Для имён этой зоны сертификатов нет.</td></tr>`));
  }
  L.recFilter = () => {
    const q = $('#rq').value.trim().toLowerCase(), t = $('#rt').value;
    document.querySelectorAll('tr[data-q]').forEach(tr => { tr.hidden = (q && !tr.dataset.q.includes(q)) || (t && tr.dataset.t !== t); });
  };
  L.checkRecs = async () => { toast('Проверяю записи в DNS…'); await loadRecords(true); render(); };
  L.openZone = name => {
    const nw = !name, Z = nw ? { name: '', provider: (L.dm.providers[0] || {}).id || 'manual' } : L.dm.zones.find(z => z.name === name);
    const opts2 = (L.dm.providers || []).map(p => `<option value="${p.id}" ${Z.provider === p.id ? 'selected' : ''}>${DNSK[p.kind][0]} · ${esc(p.hint)}</option>`).join('') + `<option value="manual" ${Z.provider === 'manual' ? 'selected' : ''}>Вручную</option>`;
    dialog(nw ? 'Новый домен' : 'Зона ' + esc(name), nw ? 'Панель проверит, что провайдер обслуживает зону, и создаст записи для сервера.' : '', `
      <div class="fld"><label for="zz1">Зона</label><input id="zz1" class="mono" value="${esc(Z.name)}" placeholder="example.com" ${nw ? '' : 'readonly'} list="zzl"><datalist id="zzl"></datalist></div>
      <div><div class="fld"><label for="zz2">Где управляется DNS</label><select id="zz2" onchange="LIVE.zoneProv(this.value)">${opts2}</select></div><div class="hint">Через API панель сама создаёт и обновляет записи. «Вручную» — покажет, что внести у регистратора. Доступы — в «DNS-провайдерах».</div></div>
      ${nw ? `<div class="dlg-sec">Сразу создать</div><label class="chk"><input id="zz3" type="checkbox" checked>A и AAAA для имён сервера в этой зоне → адреса сервера</label><label class="chk"><input id="zz4" type="checkbox" checked>CAA для Let’s Encrypt</label><p class="hint">Записи почты (MX, SPF, DKIM, DMARC) создаёт раздел «Почта».</p>` : `<dl class="kv"><div><dt>Регистрация до</dt><dd>${untilCell(Z.reg_until)}</dd></div></dl>`}`,
      `<button class="btn pri" type="button" onclick="LIVE.zoneSave(${nw})">${nw ? 'Добавить' : 'Сохранить'}</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>${nw ? '' : `<button class="icb del" type="button" aria-label="Удалить зону" style="margin-left:auto" onclick="LIVE.zoneDel('${esc(name)}')">${ic('i-trash')}</button>`}`);
    if (nw) L.zoneProv($('#zz2').value);
  };
  // Suggest the zones the chosen provider account holds; typing by hand
  // still works if the list cannot be read.
  L.zoneProv = async id => {
    const dl = $('#zzl');
    if (!dl || id === 'manual') { if (dl) dl.innerHTML = ''; return; }
    try { const z = await api('GET', '/api/domains/provider-zones?id=' + encodeURIComponent(id)); dl.innerHTML = z.zones.map(x => `<option value="${esc(x)}">`).join(''); } catch (e) { /* typed by hand */ }
  };
  // A new zone may ask the server to create records at once: "addr" (A and
  // AAAA for the server's names in this zone) and "caa" (allow Let's Encrypt).
  L.zoneSave = once(async nw => {
    const create = nw ? [$('#zz3').checked ? 'addr' : '', $('#zz4').checked ? 'caa' : ''].filter(Boolean) : [];
    const name = $('#zz1').value.trim();
    toast('Сохраняю зону…');
    try { await api('POST', '/api/domains/zone', { name, provider: $('#zz2').value, create }); closeDlg(); toast('Зона сохранена'); } catch (e) { toast(e.message); }
    await loadDomains(); L.dzRecs = null; if (nw) go('domains/' + name.toLowerCase()); else render();
  });
  L.zoneDel = name => dialog(`Удалить зону «${esc(name)}» из панели?`, 'Записи у провайдера останутся; панель просто перестанет вести эту зону.', '', `<button class="btn danger" type="button" onclick="LIVE.zoneDelGo('${esc(name)}')">Удалить</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>`);
  L.zoneDelGo = async name => { closeDlg(); try { await api('POST', '/api/domains/zone', { name, delete: true }); toast('Зона удалена из панели'); } catch (e) { toast(e.message); } L.dz = null; await loadDomains(); go('domains'); };
  L.openRec = i => {
    const nw = i < 0, r = nw ? { type: 'A', name: '', value: '', priority: 10, ttl: 0 } : L.dzRecs[i], own = L.can('domains');
    dialog(nw ? 'Новая запись' : 'Запись ' + esc(r.name) + ' ' + esc(r.type), esc(L.dz) + (r.ours ? ' · создана панелью' : ''), `
      <div class="fld"><label for="rr1">Тип</label><select id="rr1" ${nw ? '' : 'disabled'} onchange="$('#rrP').hidden=!['MX','SRV'].includes(this.value);$('#rrA').hidden=!['A','AAAA'].includes(this.value)">${['A', 'AAAA', 'CNAME', 'MX', 'TXT', 'CAA', 'SRV', 'NS'].map(t => `<option ${t === r.type ? 'selected' : ''}>${t}</option>`).join('')}</select></div>
      <div><div class="fld"><label for="rr2">Имя</label><input id="rr2" class="mono" value="${esc(r.name)}" placeholder="@" ${own ? '' : 'readonly'}></div><div class="hint">@ — сама зона ${esc(L.dz)}.</div></div>
      <div id="rrP" ${['MX', 'SRV'].includes(r.type) ? '' : 'hidden'}><div class="fld"><label for="rr3">Приоритет</label><input id="rr3" class="num" value="${r.priority || 10}"></div></div>
      <div class="fld"><label for="rr4">Значение</label><input id="rr4" class="mono" value="${esc(r.value)}" placeholder="${{ A: '203.0.113.10', AAAA: '2001:db8::10', MX: 'mail.example.net', CAA: '0 issue &quot;letsencrypt.org&quot;', SRV: '5 443 vpn.example.net' }[r.type] || ''}"></div>
      <div class="fld"><label for="rr5">TTL</label><select id="rr5">${TTLS.map(([v, l]) => `<option value="${v}" ${(r.ttl || 0) === v ? 'selected' : ''}>${l}</option>`).join('')}</select></div>
      <label class="chk" id="rrA" ${['A', 'AAAA'].includes(r.type) ? '' : 'hidden'}><input id="rr6" type="checkbox" ${r.auto ? 'checked' : ''}>Обновлять при смене IP сервера</label>`,
      own ? `<button class="btn pri" type="button" onclick="LIVE.recSave(${i})">${nw ? 'Добавить' : 'Сохранить'}</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>${nw ? '' : `<button class="icb del" type="button" aria-label="Удалить запись" style="margin-left:auto" onclick="LIVE.recDel(${i})">${ic('i-trash')}</button>`}` : `<button class="btn" type="button" onclick="closeDlg()">Закрыть</button>`);
  };
  // "auto" on an A/AAAA record makes the server update it when the server's
  // own IP addresses change.
  L.recSave = once(async i => {
    const old = i >= 0 ? L.dzRecs[i] : {};
    const rec = { id: old.id || '', type: $('#rr1').value, name: $('#rr2').value.trim() || '@', value: $('#rr4').value.trim(), priority: parseInt($('#rr3').value, 10) || 0, ttl: +$('#rr5').value };
    try { await api('POST', '/api/domains/record', { zone: L.dz, record: rec, auto: $('#rr6').checked }); closeDlg(); toast('Запись сохранена'); } catch (e) { toast(e.message); }
    await loadRecords(); render();
  });
  L.recDel = async i => { closeDlg(); try { await api('POST', '/api/domains/record', { zone: L.dz, record: { id: L.dzRecs[i].id }, delete: true }); toast('Запись удалена'); } catch (e) { toast(e.message); } await loadRecords(); render(); };
  // Certificate dialog. HTTP-01 proves the name through the web server on :80
  // (the name must point at this server); DNS-01 proves it with a TXT record
  // written through the zone's DNS provider (needed for *. names). "use" says
  // where the certificate goes: the node, the panel or mail.
  L.openCert = (id, pre) => {
    const nw = !id, c = nw ? { names: pre || [], method: 'http-01', use: 'node' } : L.dm.certs.find(x => x.id === id), own = L.can('domains');
    const mailOn = pkgOn('Почтовый сервер');
    dialog(nw ? 'Новый сертификат' : 'Сертификат ' + esc(c.names[0]), nw ? 'Let’s Encrypt. Проверка DNS-01 нужна для имён, которые не смотрят на этот сервер, и для *.' : '', `
      <div><div class="fld"><label for="ce1">Имена</label><input id="ce1" class="mono" value="${esc(c.names.join(', '))}" placeholder="vpn.example.net, mail.example.net"></div><div class="hint">Через запятую. *.example.net — только с проверкой DNS-01.${nw ? '' : ' Сертификат ноды должен включать её имя, панели — имя панели.'}</div></div>
      <div class="fld"><label for="ce2">Проверка</label><select id="ce2"><option value="dns-01" ${c.method === 'dns-01' ? 'selected' : ''}>DNS-01 — через DNS-провайдера зоны</option><option value="http-01" ${c.method !== 'dns-01' ? 'selected' : ''}>HTTP-01 — через веб-сервер на :80</option></select></div>
      <div class="fld"><label for="ce3">Где использовать</label><select id="ce3" ${nw ? '' : 'disabled'}>${Object.entries(USE).filter(([k]) => k !== 'mail' || mailOn || c.use === 'mail').map(([k, l]) => `<option value="${k}" ${c.use === k ? 'selected' : ''}>${l}</option>`).join('')}</select></div>
      ${nw ? '' : `<dl class="kv"><div><dt>Издатель</dt><dd>${esc(c.issuer || '—')}</dd></div><div><dt>Действует до</dt><dd>${c.until ? new Date(c.until).toLocaleDateString(LOC()) : '—'}</dd></div><div><dt>Ключ</dt><dd>${esc(c.key || '—')}</dd></div></dl>`}`,
      own ? `<button class="btn pri" type="button" onclick="LIVE.certIssue('${nw ? '' : c.id}')">${nw ? 'Выпустить' : 'Выпустить заново'}</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>${nw || c.fixed ? '' : `<button class="icb del" type="button" aria-label="Удалить сертификат" style="margin-left:auto" onclick="LIVE.certDel('${c.id}')">${ic('i-trash')}</button>`}` : `<button class="btn" type="button" onclick="closeDlg()">Закрыть</button>`);
  };
  // Issuing runs as a job (the node may restart to load the new certificate).
  // The built-in node and panel certificates are reissued by their "use"
  // rather than by id.
  L.certIssue = once(async id => {
    const names = $('#ce1').value.split(/[\s,]+/).filter(Boolean), method = $('#ce2').value, use = $('#ce3').value;
    closeDlg(); toast('Выпускаю сертификат: это займёт до пары минут…');
    try { await job('/api/domains/cert', { names, method, use, id: id === 'node' || id === 'panel' ? '' : id }); toast('Сертификат выпущен'); } catch (e) { toast(e.message); }
    await loadDomains(); render();
  });
  L.certDel = async id => { closeDlg(); try { await api('POST', '/api/domains/cert/delete', { id }); toast('Сертификат удалён'); } catch (e) { toast(e.message); } await loadDomains(); render(); };
  L.openPem = () => dialog('Загрузить сертификат', 'Свой сертификат от другого центра. Продлевать его вы будете сами.', `
      <div class="fld"><label for="pm1">Сертификат и цепочка (PEM)</label><textarea id="pm1" class="mono ta" rows="5" placeholder="-----BEGIN CERTIFICATE-----"></textarea></div>
      <div class="fld"><label for="pm2">Закрытый ключ (PEM)</label><textarea id="pm2" class="mono ta" rows="4" placeholder="-----BEGIN PRIVATE KEY-----"></textarea></div>
      <div class="acts" style="margin:0"><label class="btn sm" style="cursor:pointer">${ic('i-up', 16)}Выбрать файлы<input type="file" multiple accept=".pem,.crt,.key,.cer,text/plain" hidden onchange="LIVE.pemFiles(this)"></label></div>
      <div class="fld"><label for="pm3">Где использовать</label><select id="pm3">${Object.entries(USE).filter(([k]) => k !== 'mail' || pkgOn('Почтовый сервер')).map(([k, l]) => `<option value="${k}">${l}</option>`).join('')}</select></div>`,
    `<button class="btn pri" type="button" onclick="LIVE.pemGo()">Загрузить</button><button class="btn" type="button" onclick="closeDlg()">Отмена</button>`);
  // Picked files are sorted by content: a private key goes to the key field,
  // anything else to the certificate field.
  L.pemFiles = inp => { const fs = [...inp.files]; inp.value = ''; for (const f of fs) f.text().then(t => { if (/PRIVATE KEY/.test(t)) $('#pm2').value = t; else $('#pm1').value = t; }); };
  L.pemGo = once(async () => {
    const body = { fullchain: $('#pm1').value, key: $('#pm2').value, use: $('#pm3').value };
    closeDlg(); toast('Устанавливаю сертификат…');
    try { await job('/api/domains/cert/upload', body); toast('Сертификат установлен'); } catch (e) { toast(e.message); }
    await loadDomains(); render();
  });
  L.openProviders = () => {
    const ips = (L.dm.server_ips || []).filter(x => !x.includes(':')).join(', ');
    dialog('DNS-провайдеры', 'Доступы, через которые панель ведёт записи зон и проходит проверку DNS-01. Хранятся только на этом сервере.',
      (L.dm.providers.length ? table(['Провайдер', 'Доступ', 'Зоны', { t: '', r: 1 }], L.dm.providers.map(p => `<tr><td><b>${DNSK[p.kind][0]}</b></td><td class="mono">${esc(p.hint)}${p.user ? ' · ' + esc(p.user) : ''}</td><td class="mono">${esc(p.zones.join(', ') || '—')}</td><td class="r"><div class="cell-acts"><button class="icb del" type="button" aria-label="Удалить доступ" onclick="LIVE.provDel('${p.id}')">${ic('i-trash')}</button></div></td></tr>`).join('')) : '<p class="mute">Доступов нет.</p>') + `
      <div class="dlg-sec">Добавить</div>
      <div class="fld"><label for="dp1">Провайдер</label><select id="dp1" onchange="const nc=this.value==='namecheap';$('#dpNc').hidden=!nc;$('#dpK').textContent=nc?'API-ключ':'API-токен';$('#dpH').textContent=LIVE.dnsHint(this.value)">${['cloudflare', 'digitalocean', 'namecheap'].map(k => `<option value="${k}">${DNSK[k][0]}</option>`).join('')}</select></div>
      <div id="dpNc" hidden><div class="fld"><label for="dp3">Пользователь API</label><input id="dp3" name="nc-api-user" autocomplete="off" spellcheck="false"></div><div class="hint">Имя аккаунта Namecheap, не e-mail. Белый IP для API Namecheap: <span class="mono">${esc(ips || '—')}</span></div></div>
      <div><div class="fld"><label for="dp2" id="dpK">API-токен</label><input id="dp2" name="dns-api-key" class="mono" type="password" autocomplete="new-password"></div><div class="hint" id="dpH">${DNSK.cloudflare[1]}</div></div>`,
      `<button class="btn pri" type="button" onclick="LIVE.provAdd()">Проверить и добавить</button><button class="btn" type="button" onclick="closeDlg()">Закрыть</button>`);
  };
  L.dnsHint = k => DNSK[k][1];
  // The server checks the token against the provider before it stores it.
  L.provAdd = once(async () => {
    const b = { kind: $('#dp1').value, token: $('#dp2').value, user: $('#dp3').value };
    toast('Проверяю доступ…');
    try { await api('POST', '/api/domains/provider', b); toast('Доступ проверен и добавлен'); await loadDomains(); if (L.me) L.openProviders(); } catch (e) { toast(e.message); }
  });
  L.provDel = async id => { try { await api('POST', '/api/domains/provider', { id, delete: true }); toast('Доступ удалён'); } catch (e) { toast(e.message); } await loadDomains(); if (L.me) L.openProviders(); };

  /* ── setup wizard ── */
  // Five full-screen steps for the owner of a fresh server (the mock's WZ
  // titles, S.wz.step 1..5): 1 create the owner with the setup code printed
  // by the installer (/api/setup); 2 the server's domain names and their DNS
  // records; 3 Let's Encrypt certificates; 4 the first network member and
  // its key; 5 extra packages. The mock's wzNext button handler is replaced
  // below; W holds what the steps typed and checked so far.

  // The zone of a host name: drop the first label unless the name is already
  // a two-label domain ("vpn.example.net" -> "example.net").
  const parentZone = n => { n = String(n || '').trim().toLowerCase().replace(/\.$/, ''); const i = n.indexOf('.'); return (i < 0 || n.indexOf('.', i + 1) < 0) ? n : n.slice(i + 1); };
  // The records step 2 needs: A/AAAA for each host name inside the zone to
  // each server address, plus a CAA record that allows Let's Encrypt.
  const dnsRows = (zone, hosts, ips) => {
    const rows = [];
    for (const h of (hosts || []).filter(Boolean).map(x => x.trim().toLowerCase().replace(/\.$/, ''))) {
      if (!(h === zone || h.endsWith('.' + zone))) continue;
      const rel = h === zone ? '@' : h.slice(0, -(zone.length + 1));
      for (const ip of ips || []) rows.push([ip.includes(':') ? 'AAAA' : 'A', rel, ip]);
    }
    rows.push(['CAA', '@', '0 issue "letsencrypt.org"']);
    return rows;
  };
  const W = { name: '', check: null, busy: '', member: null, error: '', pk: {} };
  const hasCerts = w => Date.parse(w.cert_until) > Date.now() && (!w.panel_domain || Date.parse(w.panel_cert_until) > Date.now());
  const addressMode = w => !w.install_ip ? 'own' : W.addressMode || (w.free_retry_at || (w.free_name && w.free_name === w.domain) ? 'free' : w.domain === w.install_ip ? 'ip' : 'own');
  const waitingForName = w => w?.free_retry_at && w.free_name && w.domain === w.install_ip
    ? `<div class="note-s" role="status" data-name-pending>
        <p>${pill('Ожидаем сертификат', 'warn')} <span class="mono">${esc(w.free_name)}</span></p>
        <p>Достигнут лимит Let’s Encrypt. Нода работает по IP. Панель автоматически переключит ноду на поддомен после выдачи сертификата.</p>
        <p class="hint">Следующая попытка не раньше <time>${new Date(w.free_retry_at * 1000).toLocaleString(LOC())}</time></p>
      </div>` : '';
  const refreshWizard = async () => {
    L.wz = await api('GET', '/api/wizard');
    L.info = L.wz.node;
  };
  function addressOptions(w, mode) {
    if (!w.install_ip) return '';
    const choice = (id, title, hint) => `<button type="button" class="opt ${mode === id ? 'on' : ''}" aria-pressed="${mode === id}" ${W.busy ? 'disabled' : ''} onclick="LIVE.addressMode('${id}')"><b>${title}</b><span>${esc(hint)}</span></button>`;
    return `<h1>Адрес сервера</h1><div class="opts">
      ${choice('ip', 'По IP', w.install_ip)}
      ${choice('own', 'Свой домен', 'DNS')}
      ${w.free_zone ? choice('free', 'Бесплатный поддомен', '.' + w.free_zone) : ''}
      </div>`;
  }
  L.addressMode = mode => {
    W.addressMode = mode;
    W.error = '';
    redraw();
  };
  const changeIPMode = async (w, name) => {
    if (name === w.domain && !w.free_retry_at) return;
    try {
      await job('/api/domain', { name, panel: w.install_ip });
    } finally {
      await refreshWizard();
    }
    W.member = null;
  };
  L.releaseName = () => {
    if (!confirm('Освободить поддомен навсегда? Старые профили с этим именем перестанут работать.')) return;
    return work('Освобождаю поддомен…', async () => {
      const w = L.wz;
      if (w.domain === w.free_name) await changeIPMode(w, w.install_ip);
      try {
        await api('POST', '/api/wizard/subdomain', { action: 'release' });
      } finally {
        await refreshWizard();
      }
      W.addressMode = L.wz.domain === w.install_ip ? 'ip' : 'own';
    });
  };
  // wizard package ids (the mock's) → catalog keys
  const WK = { mtp: 'mtproto', sstpin: 'sstp-server', vless: 'vless', trojan: 'trojan', ss: 'ss', wg: 'wireguard', ovpn: 'openvpn', zt: 'zerotier', xrayc: 'xray', f2b: 'fail2ban', mail: 'mail', antispam: 'antispam', webmail: 'webmail' };
  const step = () => S.wz.step;
  const wzHead = () => `<ol class="wz-steps" aria-label="Шаги">${WZ.map((t, i) => `<li class="${i + 1 < step() ? 'done' : i + 1 === step() ? 'cur' : ''}" ${i + 1 === step() ? 'aria-current="step"' : ''}><span>${i + 1 < step() ? '✓' : i + 1}</span>${i === 1 && L.wz?.install_ip ? 'Адрес сервера' : t}</li>`).join('')}</ol>`;
  const busy = () => W.busy ? `<div class="steps-log"><div><span class="sl run">…</span>${esc(W.busy)}</div></div>` : '';
  const err = () => W.error ? `<p class="note-s" style="color:var(--bad)">${esc(W.error)}</p>` : '';

  // wizardView draws the current step. w is the server's view of progress
  // (/api/wizard: domain, certificates, member count, server IPs), info the
  // node's current names.
  function wizardView() {
    const s = step(), w = L.wz || {}, info = L.info || {};
    let body = '', next = 'Дальше', skip = '';
    if (s === 1) {
      body = `<h1>Администратор панели</h1><p class="fs-d">Первый пользователь панели — владелец. Других можно добавить потом.</p>
        <div><div class="fld"><label for="w1code">Код установки</label><input id="w1code" class="mono" autocomplete="off" placeholder="из вывода установщика"></div><div class="hint">Показан в конце установки и лежит в <span class="mono">/var/lib/loft-panel/setup.code</span></div></div>
        <div class="fld"><label for="w1a">Имя пользователя</label><input id="w1a" value="admin" autocomplete="username"></div>
        <div><div class="fld"><label for="w1b">Пароль</label><input id="w1b" type="password" autocomplete="new-password" data-pw-min="9"></div><div class="hint" data-pw-hint>Не короче 9 знаков.</div></div>
        <div><div class="fld"><label for="w1c">Пароль ещё раз</label><input id="w1c" type="password" autocomplete="new-password" data-pw-same="w1b"></div><div class="hint" data-pw-hint></div></div>
        <div class="fld"><label for="w1d">Язык панели</label><select id="w1d">${opts(LANGS, (window.I18N && I18N.lang) || 'ru')}</select></div>`;
      next = 'Создать владельца';
    } else if (s === 2 && addressMode(w) !== 'own') {
      const mode = addressMode(w);
      body = addressOptions(w, mode);
      if (mode === 'ip') {
        body += '<p class="fs-d">Панель и клиенты работают по IP. Сертификат Let’s Encrypt продлевается автоматически. Оставьте порт 80/TCP открытым.</p>';
        if (w.free_retry_at) {
          body += '<p class="note-s">Выбор IP отменит автоматический переход на поддомен.</p>';
          next = 'Отменить переход и оставить IP';
        } else if (w.domain !== w.install_ip) {
          body += '<p class="note-s">Понадобится обновить профили клиентов.</p>';
          next = 'Вернуться на IP';
        }
      } else {
        body += '<p class="fs-d">Имя для клиентов выдаётся по правилам зоны. Панель останется доступна по IP. Служба имён получит публичный IP сервера.</p>';
        body += '<p class="hint">Панель продлевает аренду каждые 6 часов. Через 48 часов без продления публикация в DNS приостанавливается. До окончания аренды та же нода может восстановить запись.</p>';
        if (w.free_name) {
          body += waitingForName(w) || `<p class="mono">${esc(w.free_name)}</p>`;
          if (w.free_until * 1000 > Date.now()) body += `<p class="hint">Действует до <time>${new Date(w.free_until * 1000).toLocaleString(LOC())}</time></p>`;
          else body += `<p class="note-s">${w.domain === w.install_ip ? 'Срок аренды истёк. Получите новое имя.' : 'Срок аренды истёк. Вернитесь на IP и получите новое имя.'}</p>`;
          body += `<div><button type="button" class="btn" ${W.busy ? 'disabled' : ''} onclick="LIVE.releaseName()">Освободить поддомен</button></div>`;
        }
        if (w.free_retry_at) next = 'Продолжить по IP';
        else if (w.free_until * 1000 > Date.now() && (w.domain === w.install_ip || w.domain === w.free_name)) next = 'Использовать поддомен';
        else if (w.domain !== w.install_ip) {
          if (!w.free_name || w.free_until * 1000 > Date.now()) body += '<p class="note-s">Для нового поддомена сначала вернитесь на IP.</p>';
          next = 'Вернуться на IP';
        } else next = 'Получить поддомен';
      }
    } else if (s === 2) {
      if (!L.dm) loadDomains().then(() => { if (step() === 2) redraw(); });
      const curNode = info.host || '', curPanel = info.panel && info.panel !== info.host ? info.panel : '';
      if (W.sep === undefined) W.sep = !!curPanel && curPanel !== w.install_ip;
      if (W.prov === undefined) W.prov = ((L.dm || {}).providers || [])[0] ? L.dm.providers[0].kind : 'cloudflare';
      const current = w.domain || curNode;
      const name = W.name || (isIPv4(current) || current === w.free_name ? '' : current);
      const panel = W.panel !== undefined ? W.panel : (curPanel === w.install_ip ? '' : (w.panel_domain || curPanel));
      const zone = W.zone || parentZone(name);
      const apiDNS = W.prov && W.prov !== 'manual';
      const have = ((L.dm || {}).providers || []).find(p => p.kind === W.prov);
      const ips = w.server_ips || [];
      const line = c => !c ? '' : c.error ? `<p class="note-s" style="color:var(--bad)"><span class="mono">${esc(c.name)}</span>: ${c.error === 'does not resolve' ? 'пока не находится в DNS — добавьте A-запись и подождите несколько минут' : 'это не имя вида vpn.example.net'}</p>`
        : c.match ? `<p class="note-s">${pill('ok', 'ok')} <span class="mono">${esc(c.name)}</span> → <span class="mono">${esc(c.ips.join(', '))}</span> — это этот сервер.</p>`
        : `<p class="note-s" style="color:var(--bad)"><span class="mono">${esc(c.name)}</span> указывает на <span class="mono">${esc(c.ips.join(', '))}</span>, а этот сервер — <span class="mono">${esc(c.server_ips.join(', '))}</span>. Исправьте A-запись у регистратора.</p>`;
      const changed = name !== curNode || (W.sep ? panel : w.install_ip || '') !== curPanel;
      const hosts = [name].concat(W.sep && panel ? [panel] : []);
      const recs = dnsRows(zone, hosts, ips);
      // what DNS holds now for these records, and the zone's registration
      const nowKey = JSON.stringify([zone, recs]);
      if (W.nowKey !== nowKey && zone.includes('.')) {
        W.nowKey = nowKey; W.now = null;
        api('POST', '/api/domain/now', { zone, records: recs.map(r => ({ type: r[0], name: r[1], value: r[2] })) })
          .then(v => { if (W.nowKey === nowKey) { W.now = v; if (step() === 2) L.redrawKeep(); } }, () => {});
      }
      const nowCell = i => { const x = W.now && W.now.records[i]; return !x ? '<span class="mute">…</span>' : x.check === 'ok' ? pill('уже есть', 'ok') : x.now.length ? `<span class="mono">${esc(x.now.join(', '))}</span>` : '<span class="mute">нет записи</span>'; };
      body = (w.install_ip ? addressOptions(w, 'own') : '<h1>Домен сервера</h1>') + `<p class="fs-d">Клиенты подключаются по этому имени, на него же выпускается сертификат. Через DNS-провайдера панель сама создаст записи на адрес <span class="mono">${esc(ips.join(', ') || '—')}</span>.</p>
        <div><div class="fld"><label for="w2a">Имя для подключения клиентов</label><input id="w2a" class="mono" value="${esc(name)}" placeholder="api.example.net" oninput="LIVE.W.name=this.value;LIVE.W.check=null;LIVE.W.zone=LIVE.W.zone||''"></div><div class="hint">Попадает в ссылки loft:// и профили участников сети.${W.now && W.now.reg_until ? ` Зона ${esc(zone)} · регистрация до ${new Date(W.now.reg_until).toLocaleDateString(LOC())}.` : ''}</div></div>${line(W.check)}
        <label class="chk"><input id="w2sep" type="checkbox" ${W.sep ? 'checked' : ''} onchange="LIVE.W.sep=this.checked;LIVE.W.pcheck=null;LIVE.redrawKeep()"><span>Отдельное имя для панели<span class="hint" style="display:block;margin:0">Тот, кто проверяет адрес ноды, увидит обычную страницу веб-сервера и сертификат только с именем ноды — панель там не найти. Оба имени указывают на один IP, и по истории DNS это видно.</span></span></label>
        ${W.sep ? `<div class="fld"><label for="w2p">Имя панели</label><input id="w2p" class="mono" value="${esc(panel)}" placeholder="panel.example.net" oninput="LIVE.W.panel=this.value;LIVE.W.pcheck=null"></div>${line(W.pcheck)}` : ''}
        <div><div class="fld"><label for="w2z">Зона</label><input id="w2z" class="mono" value="${esc(zone)}" placeholder="example.net" list="w2zl" oninput="LIVE.W.zone=this.value"></div><div class="hint">В этой зоне панель ведёт записи. Подсказки — из зон провайдера.</div></div><datalist id="w2zl">${(W.pz || []).map(x => `<option value="${esc(x)}">`).join('')}</datalist>
        <div class="dlg-sec">Где управляется DNS зоны</div>
        <div class="opts">${['cloudflare', 'digitalocean', 'namecheap', 'manual'].map(k => `<button type="button" class="opt ${W.prov === k ? 'on' : ''}" aria-pressed="${W.prov === k}" onclick="LIVE.pickProv('${k}')"><b>${DNSK[k][0]}</b><span>${DNSK[k][1]}</span></button>`).join('')}</div>
        ${apiDNS ? (have ? `<p class="note-s">${pill('ok', 'ok')} <b>${DNSK[W.prov][0]}</b> · <span class="mono">${esc(have.hint)}</span>. Доступ уже добавлен.</p>` :
          `${W.prov === 'namecheap' ? `<div><div class="fld"><label for="w2nc">Пользователь API</label><input id="w2nc" name="nc-api-user" autocomplete="off" spellcheck="false" value="${esc(W.ncuser || '')}" oninput="LIVE.W.ncuser=this.value"></div><div class="hint">Имя аккаунта Namecheap, не e-mail. Белый IP для API Namecheap: <span class="mono">${esc((ips.filter(x => !x.includes(':'))[0]) || '—')}</span></div></div>` : ''}
           <div><div class="fld"><label for="w2b">${W.prov === 'namecheap' ? 'API-ключ' : 'API-токен'} ${DNSK[W.prov][0]}</label><input id="w2b" name="dns-api-key" class="mono" type="password" autocomplete="new-password" value="${esc(W.token || '')}" oninput="LIVE.W.token=this.value"></div><div class="hint">${DNSK[W.prov][1]}</div></div>
           <div class="acts" style="margin:0"><button class="btn sm" type="button" onclick="LIVE.checkProv()">Проверить</button></div>`) :
          `<p class="note-s">Внесите записи ниже у регистратора. Сертификат выпустится по HTTP-01, когда имя начнёт указывать на сервер.</p>
           <div class="acts" style="margin:0"><button class="btn sm" type="button" onclick="LIVE.checkName()">Проверить DNS</button></div>
           ${dnsBad() ? `<label class="chk"><input id="w2force" type="checkbox" ${W.force ? 'checked' : ''} onchange="LIVE.W.force=this.checked"><span>Всё равно продолжить<span class="hint" style="display:block;margin:0">Например, DNS ещё обновляется или сервер за NAT. Сертификат Let’s Encrypt не выпустится, пока имя не начнёт указывать сюда.</span></span></label>` : ''}`}
        <div class="dlg-sec">${apiDNS ? 'Панель создаст записи' : 'Нужны записи'}</div>
        ${table(['Тип', 'Имя', 'Значение', 'Сейчас'], recs.map((r, i) => `<tr><td class="mono">${esc(r[0])}</td><td class="mono">${esc(r[1])}</td><td class="mono">${esc(r[2])}</td><td>${nowCell(i)}</td></tr>`).join('') || `<tr><td colspan="4" class="mute">Нет адресов сервера — A и AAAA не создать. CAA для Let’s Encrypt всё равно будет.</td></tr>`)}
        <p class="hint" style="margin:0">Сейчас нода — <span class="mono">${esc(curNode || '—')}</span>, панель — <span class="mono">${esc(curPanel || curNode || '—')}</span>.${changed ? ' При смене имён нода перезапустится — подключения прервутся на пару секунд.' : ''}</p>`;
      next = apiDNS ? 'Создать записи и дальше' : (changed ? 'Сменить имена и дальше' : 'Дальше');
      if (w.install_ip && !W.sep) body += '<p class="hint">Панель останется доступна по IP.</p>';
      if (!w.install_ip) skip = 'Пропустить';
    } else if (s === 3) {
      const until = w.cert_until ? new Date(w.cert_until) : null;
      const pd = w.panel_domain, puntil = w.panel_cert_until ? new Date(w.panel_cert_until) : null;
      const row = (who, name, u) => `<p class="note-s">${u ? pill('до ' + u.toLocaleDateString(LOC()), 'ok') : pill('самоподписанный', 'warn')} ${who} <span class="mono">${esc(name)}</span></p>`;
      const dns01 = !isIPv4(w.domain) && !isIPv4(pd) && ((L.dm || {}).zones || []).some(z => z.provider && z.provider !== 'manual' && (w.domain === z.name || w.domain?.endsWith('.' + z.name)));
      body = `<h1>Сертификат</h1><p class="fs-d">Let’s Encrypt${pd ? ' — отдельный для ноды и для панели, чтобы имя панели не попало в сертификат ноды' : ''}. ${dns01 ? 'Проверка DNS-01 через DNS-провайдера зоны. Порт 80 не нужен.' : 'Проверка идёт через порт 80 этого сервера — он должен быть открыт.'} Продление автоматическое. Для IP оно начинается за 72 часа до конца срока.</p>
        ${row('нода', w.domain || info.host || '—', until)}${pd ? row('панель', pd, puntil) : ''}
        ${until && (!pd || puntil) ? '' : '<p class="hint" style="margin:0">С самоподписанным сертификатом браузеры и приложения предупреждают.</p>'}
        <div class="fld" ${hasCerts(w) ? 'hidden' : ''}><label for="w3a">Почта для писем Let’s Encrypt (необязательно)</label><input id="w3a" type="email" value="${esc(w.email || '')}" placeholder="admin@example.net"></div>`;
      body += waitingForName(w);
      const all = hasCerts(w);
      next = all ? 'Дальше' : pd ? 'Выпустить сертификаты' : 'Выпустить сертификат';
      skip = all || w.install_ip ? '' : 'Оставить самоподписанный';
    } else if (s === 4) {
      const m = W.member;
      body = `<h1>Первый участник сети</h1><p class="fs-d">Устройство, которое подключится к серверу первым. Остальных — потом в «Участниках сети».</p>` + (m ? `
        <p class="note-s">${pill('создан', 'ok')} Ключ показан один раз — сохраните ссылку или файл.</p>
        <div class="cards" style="grid-template-columns:repeat(auto-fill,minmax(min(220px,100%),1fr))">${qrButton(m.qr)}
        <div style="display:flex;flex-direction:column;gap:12px;min-width:0"><div class="dlg-sec" style="margin:0">Ссылка для приложения loft</div>${uriBox(esc(m.link), 'w4link')}
        <p class="hint" style="margin:0">Откройте приложение loft на устройстве и отсканируйте код или вставьте ссылку.</p></div></div>
        <div class="acts" style="margin:0"><button class="btn sm pri" type="button" onclick="LIVE.copy('#w4link')">Копировать ссылку</button><button class="btn sm" type="button" onclick="LIVE.download(LIVE.W.member.id + '.loft', LIVE.W.member.file)">${ic('i-down', 16)}Скачать .loft</button><button class="btn sm" type="button" onclick="LIVE.copy('#w4file')">Копировать файл</button></div>
        <details class="adv"><summary>Файл .loft</summary><textarea id="w4file" class="mono ta" rows="12" readonly style="width:100%;margin-top:12px">${esc(m.file)}</textarea></details>` : `
        <div class="fld"><label for="w4a">Имя</label><input id="w4a" value="Alice" oninput="var i=$('#w4b');if(!i.dataset.touched)i.value=this.value.toLowerCase().replace(/[^a-z0-9._-]+/g,'-').replace(/^-+|-+$/g,'')+'-phone'"></div>
        <div><div class="fld"><label for="w4b">Идентификатор</label><input id="w4b" class="mono" value="alice-phone" oninput="this.dataset.touched=1"></div><div class="hint">Латиница, цифры, точка, дефис, подчёркивание.</div></div>`);
      next = m ? 'Дальше' : 'Создать и выдать ключ';
      skip = m ? '' : 'Пропустить';
    } else {
      // The mock's first choice of packages, limited to what the catalog has.
      const have = new Set(((L.pk && L.pk.packages) || []).filter(p => !p.base && !p.installed).map(p => p.key));
      const groups = WPK.map(([g, items]) => [g, items.filter(x => have.has(WK[x[0]]) && (!x[3] || W.pk[x[3]]))]).filter(([, l]) => l.length);
      const n = groups.flatMap(g => g[1]).filter(x => W.pk[x[0]]);
      const mb = n.reduce((s, x) => s + ((L.pk.packages.find(p => p.key === WK[x[0]]) || {}).disk_mb || 0), 0);
      body = `<h1>Что ещё поставить</h1><p class="fs-d">Нода loft, веб-сервер и панель уже стоят; SSTP-клиент встроен. Остальное — по выбору. Можно ничего не отмечать и поставить позже в «Пакетах».</p>
        ${!L.pk ? loadMessage('packages') : groups.map(([g, items]) => `<fieldset class="pk-g"><legend>${g}</legend>${items.map(x => `<label class="pk ${x[3] ? 'sub' : ''}"><input type="checkbox" ${W.pk[x[0]] ? 'checked' : ''} onchange="LIVE.W.pk['${x[0]}']=this.checked;LIVE.redrawKeep()"><span><b>${x[1]}</b><span class="hint" style="display:block;margin:2px 0 0">${x[2]}</span></span></label>`).join('')}</fieldset>`).join('')}
        <p class="hint">${n.length ? `Выбрано ${n.length} · будет скачано около ${mb} МБ. Установка идёт в фоне: панель откроется сразу, на «Пакетах» виден её ход.` : 'Ничего не выбрано.'}</p>`;
      if (!L.pk && !readErrors.has('packages')) loadPackages().then(() => { if (step() === 5) redraw(); });
      next = n.length ? 'Установить выбранное и открыть панель' : 'Открыть панель';
    }
    const nav = `<div class="wz-foot">${s > 2 ? `<button class="btn" type="button" ${W.busy ? 'disabled' : ''} onclick="LIVE.back()">Назад</button>` : ''}
      ${skip ? `<button class="btn ghost" type="button" ${W.busy ? 'disabled' : ''} onclick="LIVE.skip()">${skip}</button>` : ''}
      <button class="btn pri" type="button" style="margin-left:auto" ${W.busy ? 'disabled' : ''} onclick="wzNext()">${next}</button></div>`;
    drawnStep = s;
    return `<div class="fs"><div class="fs-card">${fullHead('настройка сервера')}${wzHead()}<div class="wz-body">${body}${busy()}${err()}</div>${nav}</div></div>`;
  }
  L.W = W;
  // redraw keeps what was typed on the same step (an error must not wipe a password).
  let drawnStep = 0;
  const redraw = () => {
    const keep = {};
    if (drawnStep === step()) $('#full').querySelectorAll('input[id],textarea[id]').forEach(i => { keep[i.id] = i.value; });
    renderFull();
    for (const [id, v] of Object.entries(keep)) { const i = document.getElementById(id); if (i && !i.readOnly) i.value = v; }
  };
  // work shows label as progress, runs fn, and puts any error under the step.
  const work = async (label, fn) => {
    W.busy = label; W.error = ''; redraw();
    try { await fn(); } catch (e) { W.error = e.message; }
    W.busy = ''; redraw();
  };
  const advance = async () => { W.error = ''; S.wz.step++; try { L.wz = await api('GET', '/api/wizard'); L.info = L.wz.node; } catch (e) { /* keep */ } redraw(); };
  L.back = () => { W.error = ''; S.wz.step = Math.max(2, step() - 1); redraw(); };
  L.skip = () => advance();
  // Read inputs before work(): it redraws the step to show progress.
  L.redrawKeep = () => redraw();
  const bad = c => c && (c.error || !c.match);
  function dnsBad() { return bad(W.check) || (W.sep && bad(W.pcheck)); }
  const readNames = () => {
    W.name = $('#w2a').value.trim().toLowerCase().replace(/\.$/, '');
    W.sep = !!($('#w2sep') && $('#w2sep').checked);
    W.force = !!($('#w2force') && $('#w2force').checked);
    W.panel = W.sep && $('#w2p') ? $('#w2p').value.trim().toLowerCase().replace(/\.$/, '') : '';
  };
  // Ask the server whether the client name (and the panel name, if separate)
  // already resolves to this server (/api/domain/check).
  const checkBoth = async () => {
    W.check = await api('POST', '/api/domain/check', { name: W.name });
    W.pcheck = W.sep ? await api('POST', '/api/domain/check', { name: W.panel }) : null;
  };
  L.checkName = () => { readNames(); return work('Проверяю DNS…', checkBoth); };
  L.pickProv = k => { W.prov = k; W.pz = []; redraw(); if (k !== 'manual') L.loadProvZones(); };
  L.loadProvZones = async () => {
    const have = ((L.dm || {}).providers || []).find(p => p.kind === W.prov);
    if (!have) return;
    try { W.pz = (await api('GET', '/api/domains/provider-zones?id=' + encodeURIComponent(have.id))).zones || []; } catch (e) { W.pz = []; }
    if (step() === 2) redraw();
  };
  L.checkProv = () => work('Проверяю доступ…', async () => {
    await api('POST', '/api/domains/provider', { kind: W.prov, token: ($('#w2b') && $('#w2b').value) || W.token || '', user: ($('#w2nc') && $('#w2nc').value) || W.ncuser || '', check_only: true });
    toast('Доступ проверен');
  });
  // saveWizardDNS stores the DNS provider account (when it is new) and adds
  // the zone of each name to Domains, asking the server to create the A/AAAA
  // and CAA records. With "manual" the zones are only listed.
  const saveWizardDNS = async (name, panel) => {
    const zone = (($('#w2z') && $('#w2z').value) || W.zone || parentZone(name)).trim().toLowerCase().replace(/\.$/, '');
    W.zone = zone;
    const zones = [];
    if (zone) zones.push(zone);
    if (panel) {
      const pz = parentZone(panel);
      if (pz && !zones.includes(pz)) zones.push(pz);
    }
    if (!zones.length) return;
    let pid = 'manual';
    if (W.prov && W.prov !== 'manual') {
      const have = ((L.dm || {}).providers || []).find(p => p.kind === W.prov);
      if (have) pid = have.id;
      else {
        const r = await api('POST', '/api/domains/provider', { kind: W.prov, token: ($('#w2b') && $('#w2b').value) || W.token || '', user: ($('#w2nc') && $('#w2nc').value) || W.ncuser || '' });
        pid = r.id;
      }
    }
    const hosts = [name].concat(panel ? [panel] : []);
    for (const z of zones) {
      await api('POST', '/api/domains/zone', { name: z, provider: pid, create: ['addr', 'caa'], hosts });
    }
    await loadDomains();
  };

  // wzNext is the "next" button of every step: it does the step's work on the
  // server and moves on. Step 2 renames the node through a job (the node
  // restarts); if the panel now lives under another name, the browser is
  // sent there. The last step queues the chosen packages and marks the
  // wizard done (/api/wizard/done).
  window.wzNext = async () => {
    const s = step();
    if (s === 1) {
      if (!pwCheck($('#full'), true)) { toast('Проверьте пароль'); return; }
      const owner = { login: $('#w1a').value.trim(), password: $('#w1b').value, code: $('#w1code').value.trim() };
      const lang = ($('#w1d') && $('#w1d').value) || 'ru';
      return work('Создаю владельца…', async () => {
        const me = await api('POST', '/api/setup', owner);
        L.me = me; L.csrf = me.csrf; S.ver = me.version || '';
        L.portActivity = !!me.port_activity;
        $('#userBtn').textContent = me.login + ' · владелец';
        try { await api('POST', '/api/settings/panel', { session_idle: '30m', session_max: '7d', lang }); } catch (e) { /* language stays in this browser */ }
        await loadData();
        S.wz.step = 2;
        if (window.I18N) I18N.set(lang);
      });
    }
    if (s === 2 && addressMode(L.wz || {}) !== 'own') {
      const w = L.wz;
      if (addressMode(w) === 'ip') {
        return work('Проверяю адрес…', async () => {
          await changeIPMode(w, w.install_ip);
          await advance();
        });
      }
      if (w.free_retry_at) return advance();
      return work('Проверяю поддомен…', async () => {
        if (!(w.free_until * 1000 > Date.now()) || (w.domain !== w.install_ip && w.domain !== w.free_name)) {
          if (w.domain !== w.install_ip) {
            await changeIPMode(w, w.install_ip);
            W.addressMode = 'ip';
            return;
          }
          await api('POST', '/api/wizard/subdomain', { action: 'claim' });
          await refreshWizard();
          return;
        }
        const check = await api('POST', '/api/domain/check', { name: w.free_name });
        if (!check.match || !check.ips.includes(w.install_ip)) throw new Error('Запись DNS пока не видна. Повторите через минуту.');
        W.busy = 'Проверяю имя и порт 80, запрашиваю сертификат у Let’s Encrypt…'; redraw();
        await changeIPMode(w, w.free_name);
        await advance();
      });
    }
    if (s === 2) {
      readNames();
      W.token = ($('#w2b') && $('#w2b').value) || W.token || '';
      W.ncuser = ($('#w2nc') && $('#w2nc').value) || W.ncuser || '';
      W.zone = ($('#w2z') && $('#w2z').value) || W.zone || '';
      const name = W.name, panel = W.sep ? W.panel : (L.wz?.install_ip || '');
      if (W.sep && (!panel || panel === name)) { W.error = 'Имя панели должно отличаться от имени для клиентов'; redraw(); return; }
      const info = L.info || {}, curPanel = info.panel && info.panel !== info.host ? info.panel : '';
      const apiDNS = W.prov && W.prov !== 'manual';
      if (apiDNS && !((L.dm || {}).providers || []).some(p => p.kind === W.prov) && (!W.token || (W.prov === 'namecheap' && !W.ncuser))) { W.error = 'Нужен токен (для Namecheap — и пользователь API)'; redraw(); return; }
      return work(apiDNS ? 'Создаю записи DNS…' : 'Проверяю DNS…', async () => {
        if (!apiDNS) {
          await checkBoth();
          if (dnsBad() && !W.force) throw new Error('Имена пока не указывают на этот сервер. Исправьте A-записи или отметьте «Всё равно продолжить».');
        }
        await saveWizardDNS(name, W.sep ? panel : '');
        if (name === info.host && panel === curPanel) return advance();
        W.busy = 'Меняю имена: нода перезапускается…'; redraw();
        await job('/api/domain', { name, panel }, lost => { W.busy = lost ? 'Нода перезапускается, жду ответа…' : 'Меняю имена…'; redraw(); });
        W.check = W.pcheck = null;
        const where = panel || name;
        if (location.hostname !== where && location.hostname !== '127.0.0.1' && location.hostname !== 'localhost') {
          W.busy = 'Панель теперь на https://' + where + '/ — перехожу…'; redraw();
          await sleep(1500);
          location.href = 'https://' + where + '/';
          return;
        }
        await advance();
      });
    }
    if (s === 3) {
      if (L.wz && hasCerts(L.wz)) return advance();
      const email = $('#w3a').value.trim();
      return work('Проверяю имя и порт 80, запрашиваю сертификат у Let’s Encrypt…', async () => {
        await job('/api/cert/issue', { email }, lost => { W.busy = lost ? 'Устанавливаю сертификат: нода перезапускается…' : 'Запрашиваю сертификат у Let’s Encrypt…'; redraw(); });
        L.wz = await api('GET', '/api/wizard');
        toast('Сертификат выпущен. Обновите страницу, чтобы браузер увидел его.');
      });
    }
    if (s === 4) {
      if (W.member) return advance();
      const id = $('#w4b').value.trim(), name = $('#w4a').value.trim();
      return work('Создаю участника сети…', async () => {
        W.member = await job('/api/wizard/member', { id, name });
        await loadData();
      });
    }
    const wsub = Object.fromEntries(WPK.flatMap(g => g[1]).filter(x => x[3]).map(x => [x[0], x[3]]));
    const install = Object.keys(W.pk).filter(k => W.pk[k] && WK[k] && (!wsub[k] || W.pk[wsub[k]])).map(k => WK[k]);
    if (install.length) {
      try { await api('POST', '/api/packages/apply', { install }); } catch (e) { W.error = e.message; redraw(); return; }
    }
    try { await api('POST', '/api/wizard/done', {}); } catch (e) { if (e.status !== 401) toast(e.message); return; }
    if (L.wz) L.wz.done = true;
    if (install.length) L.pk = null;
    else if (!L.pk) await loadPackages();
    go(install.length ? 'packages' : 'main');
  };

  // Who is online changes on its own: refresh it on the pages that show it.
  // Update port lights in place. Never replace a segment editor on a timer.
  const refreshStatus = once(async () => {
    const route = S.route;
    if (!L.me || !['main', 'members', 'segments'].includes(route)) return;
    if (route === 'segments') return loadPresence(true);
    await Promise.all([loadPresence(), route === 'main' && loadOverview()]);
    if (L.me?.role === 'owner' && L.wz?.free_retry_at) {
      const pending = L.wz.free_name;
      try {
        await refreshWizard();
        if (L.wz.domain === pending && !L.wz.free_retry_at) {
          toast('Нода переключена на поддомен');
          showHost();
          if (L.can('domains', 1)) await loadDomains();
        }
      } catch (e) { /* The node may be restarting. Refresh on the next poll. */ }
    }
    if (S.route === route && !$('#dlgRoot').firstChild && !document.activeElement?.matches('input,textarea,select')) render();
  });
  setInterval(() => {
    if (L.me && S.route === 'segments' && !document.hidden) loadPresence(true);
  }, 5000);
  setInterval(refreshStatus, 30000);

  // A page restored from the back/forward cache is stale (it may still show
  // the wizard): load it fresh.
  window.addEventListener('pageshow', e => { if (e.persisted) location.reload(); });
  // #setup / #login left in history or a bookmark must not pin a screen.
  const settle = r => { if (location.hash.slice(1) !== r) history.replaceState(null, '', '#' + r); S.route = r; S.arg = ''; };

  // A single editor for named services, port mappings and IP protocols.
  const forwardKinds = {
    https: ['HTTPS', 443, 80], http: ['HTTP', 80, 80], tls: ['TLS · без расшифровки', 443, 443],
    rdg: ['RD Gateway', 443, 443], rdp: ['RDP', 13389, 3389], ssh: ['SSH', 2222, 22], wg: ['WireGuard', 51820, 51820],
    tcp: ['TCP'], udp: ['UDP'], both: ['TCP + UDP'], ip: ['Другой IP-протокол']
  };
  const fwMember = id => (L.fw.members || []).find(m => m.id === id);
  const fwDevices = id => (L.fw.table.devices || []).filter(d => d.member === id);
  const fwDevice = r => r.device && fwDevices(r.member).find(d => d.device === r.device);
  const fwName = r => {
    const d = fwDevice(r);
    if (r.device) return [d?.platform || 'Loft', r.device.slice(-10), d?.online && d.ip].filter(Boolean).join(' · ');
    return fwMember(r.member)?.name || r.member || r.ip;
  };
  const fwPort = (p, len) => p ? String(p) + (len ? '–' + (p + len) : '') : '…';
  const fwEntry = r => {
    if (r.kind === 'ip') return r.bind + ' · IP ' + r.protocol;
    if (r.kind === 'https' || r.kind === 'http') return r.kind + '://' + r.domain + (r.from === forwardKinds[r.kind][1] ? '' : ':' + r.from);
    return (r.domain || r.bind) + ':' + fwPort(r.from, r.last ? r.last - r.from : 0);
  };
  const fwDest = r => {
    const name = fwName(r) || '…';
    if (r.kind === 'ip') return name;
    const port = fwPort(r.to, r.last ? r.last - r.from : 0);
    return r.device && !fwDevice(r)?.online ? name + ' · ' + 'Порт' + ' ' + port : name + ':' + port;
  };
  const fwAccess = { ip: 'Только с указанных IP', public: 'Всем из интернета', login: 'После входа в loft', selected: 'Пользователи и роли' };
  const fwEsc = v => esc(String(v ?? ''));
  const loadForward = async () => {
    if (!L.can('forward')) return;
    const seq = L.fwSeq = (L.fwSeq || 0) + 1;
    L.fwBusy = true;
    try {
      const data = await api('GET', '/api/forward');
      if (seq !== L.fwSeq || !L.can('forward')) return;
      L.fw = data; L.fwError = '';
    } catch (e) { if (seq === L.fwSeq) L.fwError = e.message; }
    finally {
      if (seq === L.fwSeq) {
        L.fwBusy = false;
        if (S.route === 'forward') render();
      }
    }
  };
  const pollForward = () => {
    if (S.route === 'forward' && L.me && !document.hidden && !L.fwSaving && !L.fwBusy && !$('#dlgRoot .dlg-body')) loadForward();
  };
  setInterval(pollForward, 10000);
  L.forwardRefresh = loadForward;
  function forwardPage() {
    if (!L.can('forward')) return pageHead('Переадресация', 'Только для владельца');
    const head = pageHead('Переадресация', '');
    if (L.fwError) return head + `<div class="empty">${esc(L.fwError)} <button class="btn" onclick="LIVE.forwardRefresh()">Повторить</button></div>`;
    if (!L.fw) { if (!L.fwBusy) loadForward(); return head + '<p class="mute">Загружаю…</p>'; }
    const t = L.fw.table, rules = t.rules || [];
    const rows = rules.map((r, i) => {
      const st = t.status?.[r.id], label = r.label || forwardKinds[r.preset || r.kind][0];
      const expired = r.until && r.until * 1000 <= Date.now();
      const state = !r.on ? 'Выключено' : expired ? 'Срок истёк' : st?.error ? ru(st.error) : st?.waiting && !st.paused ? 'Ожидает устройство' : !st ? 'Ожидание ноды' : st.paused ? 'Вне расписания' : r.hours || 'Включено';
      const source = t.binds?.find(x => x.ip === r.bind)?.name || r.bind;
      const link = ['http','https'].includes(r.kind) && r.on && !expired;
      return `<tr class="click" onclick="LIVE.forwardEdit(${i})">
        <td onclick="event.stopPropagation()"><label class="sw"><input type="checkbox" aria-label="${esc(label)}" ${r.on ? 'checked' : ''} onchange="LIVE.forwardSwitch(${i},this)"><i></i></label></td>
        <td><b>${esc(label)}</b><span class="sub">${esc(source)} · ${esc(forwardKinds[r.kind][0])}</span></td>
        <td>${link ? `<a href="${esc(fwEntry(r))}" target="_blank" rel="noopener noreferrer" onclick="event.stopPropagation()">${esc(fwEntry(r))}</a>` : `<span class="mono">${esc(fwEntry(r))}</span>`}<span class="sub">${esc(fwAccess[r.access])}${r.sources?.length && r.access!=='ip' ? ' + IP' : ''}</span></td>
        <td>${fwEsc(fwDest(r))}${r.device?`<span class="sub">${fwEsc(r.member)}</span>`:''}${['rdp','rdg'].includes(r.preset) ? ` <button type="button" class="btn sm" onclick="event.stopPropagation();LIVE.forwardRDP(${i})">.rdp</button>` : ''}</td>
        <td>${pill(esc(state), st?.error || st?.waiting || expired ? 'warn' : r.on && st && !st.paused ? 'ok' : '')}${st ? `<span class="sub" title="${st.seen ? fwEsc(new Date(st.seen * 1000).toLocaleString(LOC())) : ''}">${st.active} / ${st.count} · ${bytes(st.bytes)}</span>` : ''}</td>
        <td><button class="icb" aria-label="Изменить" type="button" onclick="event.stopPropagation();LIVE.forwardEdit(${i})">${ic('i-edit')}</button></td></tr>`;
    }).join('');
    return head + `<div class="acts"><button class="btn pri" onclick="LIVE.forwardEdit(-1)">${ic('i-plus')}Добавить правило</button><button class="btn" onclick="LIVE.forwardRefresh()">Обновить</button></div>` +
      (rows ? table(['','Сервис','Снаружи','Внутри сети','Состояние',''],rows) : '<div class="empty">Правил пока нет</div>');
  }
  L.forwardRDP = i => {
    const r = L.fw.table.rules[i];
    const save = pc => {
      if (!/^[a-zA-Z0-9._-]+(:[0-9]{1,5})?$/.test(pc)) return toast('Укажите имя или IP компьютера');
      const body = 'full address:s:' + pc + '\r\nprompt for credentials:i:1\r\n' +
        (r.preset === 'rdg' ? 'gatewayusagemethod:i:1\r\ngatewayhostname:s:' + (r.from === 443 ? r.domain : fwEntry(r)) + '\r\n' : '');
      const a = document.createElement('a');
      a.href = URL.createObjectURL(new Blob([body], { type: 'application/rdp' }));
      a.download = (r.member || r.ip) + '.rdp'; a.click(); setTimeout(() => URL.revokeObjectURL(a.href), 5000);
      closeDlg();
    };
    if (r.preset !== 'rdg') return save(fwEntry(r));
    dialog('RD Gateway', esc(fwEntry(r)), '<div class="fld"><label for="fwpc">Компьютер за шлюзом</label><input id="fwpc"></div>', '<button class="btn pri" id="fwdown">Скачать .rdp</button>');
    $('#fwdown').onclick = () => save($('#fwpc').value.trim());
  };
  const fwStore = async (change, base = L.fw.table.base) => {
    if (L.fwSaving) return false;
    L.fwSaving = true;
    try {
      await job('/api/forward', { base, ...change });
      closeDlg(); await loadForward(); setTimeout(pollForward, 1600); toast('Сохранено'); return true;
    } catch (e) {
      const err = $('#fwErr');
      if (err) { err.hidden = false; err.textContent = e.message; err.scrollIntoView({block:'nearest'}); }
      else toast(e.message);
      return false;
    } finally { L.fwSaving = false; }
  };
  L.forwardSwitch = async (i,el) => {
    const rule = L.fw.table.rules[i]; el.disabled = true;
    if (!await fwStore({rule:{...rule,on:el.checked}})) el.checked = rule.on;
    el.disabled = false;
  };
  L.forwardFor = async btn => {
    const {member, device} = btn.dataset;
    if (!L.can('forward')) return;
    await loadForward();
    if (!btn.isConnected || !L.can('forward')) return;
    if (!L.fw || L.fwError) return toast(L.fwError || 'Устройство не найдено на этом порту');
    if (!fwMember(member) || !fwDevices(member).some(d => d.device === device)) return toast('Устройство не найдено на этом порту');
    L.forwardEdit(-1, {member, device});
  };
  L.forwardEdit = (i, target = {}) => {
    const f = L.fw, t = f.table, nw = i < 0;
    const r = nw ? { kind:'https', bind:t.binds?.[0]?.ip, from:443, to:80, on:true, access:'login', redirect:true, ...target } : t.rules[i];
    const kind = r.preset || r.kind;
    const opts = (entries,value) => entries.map(([k,l]) => `<option value="${fwEsc(k)}" ${value === k ? 'selected' : ''}>${fwEsc(l)}</option>`).join('');
    const field = (id,l,html) => `<div id="${id}Box" class="fld"><label for="${id}">${esc(l)}</label>${html}</div>`;
    const input = (id,l,v,ph='',extra='') => field(id,l,`<input id="${id}" autocomplete="off" value="${fwEsc(v)}" placeholder="${fwEsc(ph)}" ${extra}>`);
    const select = (id,l,entries,v) => field(id,l,`<select id="${id}">${opts(entries,v)}</select>`);
    const check = (id,l,v) => `<label class="chk" id="${id}Box"><input id="${id}" type="checkbox" ${v?'checked':''}>${esc(l)}</label>`;
    const checks = (entries,values,cls) => entries.map(([k,l]) => `<label class="chk"><input type="checkbox" class="${cls}" value="${fwEsc(k)}" ${(values || []).includes(k)?'checked':''}>${fwEsc(l)}</label>`).join('');
    const line = (...items) => `<div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(min(158px,100%),1fr));gap:14px">${items.join('')}</div>`;
    const modes = ks => opts(ks.map(k => [k,forwardKinds[k][0]]),kind);
    const pcs = (f.members || []).map(m => [m.id,[m.name || m.id,m.multi?(m.name && m.name!==m.id && m.id):m.ip,m.vlan?'VLAN '+m.vlan:''].filter(Boolean).join(' · ')]);
    if (r.member && !pcs.some(([id]) => id===r.member)) pcs.unshift([r.member,r.member+' · —']);
    const binds = (t.binds || []).map(a => [a.ip,a.name+' · '+a.ip]);
    if (r.bind && !binds.some(([ip]) => ip===r.bind)) binds.unshift([r.bind,r.bind+' · —']);
    const selected = r.ip ? '' : r.member || pcs[0]?.[0];
    const v = id => $('#'+id).value.trim(), on = id => $('#'+id).checked;
    const set = (id,val) => { $('#'+id).value = val; };
    const show = (id,yes) => { $('#'+id+'Box').hidden = !yes; };
    const body = line(
      select('fwBind','Вход',binds,r.bind),
      field('fwKind','Сервис',`<select id="fwKind"><optgroup label="По домену">${modes(['https','http','tls','rdg'])}</optgroup><optgroup label="По порту">${modes(['rdp','ssh','wg','tcp','udp','both'])}</optgroup>${modes(['ip'])}</select>`)) +
      line(input('fwDomain','Домен',r.domain,'nas.example.org','list="fwNames" maxlength="253"'),
        select('fwProto','Протокол',[['tcp','TCP'],['udp','UDP'],['both','TCP + UDP']],r.kind),
        input('fwNumber','Номер IP-протокола',r.protocol,'47 · GRE'),
        input('fwExt','Внешний порт',r.from ? fwPort(r.from,r.last?r.last-r.from:0) : '','8000–8010')) +
      `<datalist id="fwNames"></datalist><div class="hint" id="fwHint"></div>` +
      line(select('fwTarget','Куда',[...pcs,['','Указать IP вручную…']],selected),
        input('fwIP','Внутренний IP',r.ip,'192.168.1.20')) +
      '<fieldset id="fwDevices" hidden></fieldset>' +
      line(select('fwBackend','На устройстве',[['http','HTTP'],['https','HTTPS']],r.up_tls?'https':'http'),
        input('fwTo','Внутренний порт',r.to || '','Как внешний')) +
      line(select('fwAccess','Кому разрешить',Object.entries(fwAccess),r.access),
        input('fwSources','IP или подсеть',(r.sources || []).join(', '),'192.0.2.0/24')) +
      `<div id="fwACLBox">${line(
        '<div><b>Пользователи</b>' + checks((f.users || []).map(k=>[k,k]),r.users,'fwUser')+'</div>',
        '<div><b>Роли</b>' + checks(Object.entries(f.roles || {}).map(([id,name])=>[id,ROLE_RU[id] || name]),r.roles,'fwRole')+'</div>'
      )}</div>` +
      `<details><summary style="cursor:pointer">Дополнительно</summary><div style="display:grid;gap:12px;padding-top:12px">
       ${input('fwLabel','Описание',r.label,'','maxlength="80"')}
       ${input('fwLoginIP','Дополнительно ограничить по IP',r.access==='ip'?'':(r.sources || []).join(', '),'192.0.2.0/24')}
       ${select('fwCert','Сертификат',[['','Автоматически · Let’s Encrypt'],...Object.entries(f.certs || {})],r.cert || '')}
       ${check('fwDNS','Создать DNS-запись в управляемой зоне',r.dns)}
       ${check('fwRedirect','Перенаправлять HTTP на HTTPS',r.redirect)}
       ${check('fwRewrite','Заменить Host внутренним адресом',r.rewrite)}
       ${line(input('fwHours','Часы работы сервера',r.hours,'09:00-18:00'),input('fwUntil','Срок действия',r.until?new Date((r.until-new Date(r.until*1000).getTimezoneOffset()*60)*1000).toISOString().slice(0,16):'','','type="datetime-local"'))}
       ${line(input('fwLimit','Лимит соединений',r.limit || '','512','type="number" min="1" max="4096"'),input('fwMbps','Скорость, Мбит/с',r.mbps || '','','type="number" min="1" max="10000"'))}
       ${check('fwLog','Записывать подключения в журнал ноды',r.log)}
      </div></details><div class="uri" id="fwPreview" aria-live="polite"></div><div class="hint" style="color:var(--bad)" id="fwErr" role="alert" hidden></div>`;
    dialog(nw?'Новое правило':'Переадресация','',body,`${check('fwOn','Включить',r.on)}<button class="btn pri" type="button" id="fwSave">Сохранить</button><button type="button" class="btn" onclick="closeDlg()">Отмена</button>${nw?'':'<button type="button" class="icb del" id="fwRemove" aria-label="Удалить правило" style="margin-left:auto">'+ic('i-trash')+'</button>'}`);
    const values = cls => [...document.querySelectorAll('#dlgRoot .'+cls+':checked')].map(e=>e.value);
    let deviceMember;
    const chooseDevice = () => {
      const member = v('fwTarget'), box = $('#fwDevices');
      if (deviceMember === member) return;
      deviceMember = member;
      const show = member && (fwMember(member)?.multi || (member === r.member && r.device));
      box.hidden = !show;
      if (!show) { box.innerHTML = ''; return; }
      const devices = fwDevices(member);
      const rows = devices.map(d => `<label class="fw-device">
        <input type="radio" name="fwDevice" value="${fwEsc(d.device)}" ${r.member===member && r.device===d.device?'checked':''}>
        <span><b>${fwEsc(d.platform || 'Loft')}</b>
          <small class="mono" title="${fwEsc(d.device)}">${fwEsc([d.ip,d.device.slice(-10)].filter(Boolean).join(' · '))}</small></span>
        <span class="fw-state ${d.online?'up':''}">${d.online?'В сети':'Не в сети'}</span>
      </label>`).join('');
      box.innerHTML = '<legend>Устройство</legend>' + (rows ? `<div class="fw-options">${rows}</div>` : '') +
        '<p class="hint">' + (rows ? 'Правило сохранится при смене IP. Если устройство отключится, переадресация приостановится.' : 'Подключите устройство с обновлённым клиентом Loft, чтобы выбрать его для переадресации.') + '</p>';
    };
    const read = () => {
      const k=v('fwKind'), preset=['ssh','wg','rdp','rdg'].includes(k)?k:'';
      const kind=k==='rdg'?'tls':preset?v('fwProto'):k, web=['http','https'].includes(kind), named=web||kind==='tls';
      const raw=kind==='ip', access=v('fwAccess');
      const [from,last]=v('fwExt').split(/[-–]/).map(Number);
      return {id:r.id || '',on:on('fwOn'),label:v('fwLabel'),bind:v('fwBind'),kind,preset,domain:named?v('fwDomain').toLowerCase():'',
        from:raw?0:from,last:raw?0:last || 0,to:raw?0:Number(v('fwTo') || from),protocol:raw?Number(v('fwNumber')):0,
        member:v('fwTarget'),device:$('#fwDevices input:checked')?.value || '',ip:v('fwTarget')?'':v('fwIP'),access,
        sources:access==='public'?[]:v(access==='ip'?'fwSources':'fwLoginIP').split(/[,\s]+/).filter(Boolean),
        users:access==='selected'?values('fwUser'):[],roles:access==='selected'?values('fwRole'):[],
        cert:kind==='https'?v('fwCert'):'',dns:named&&on('fwDNS'),redirect:kind==='https'&&on('fwRedirect'),
        up_tls:web&&v('fwBackend')==='https',rewrite:web&&on('fwRewrite'),log:on('fwLog'),
        hours:v('fwHours'),until:v('fwUntil')?Date.parse(v('fwUntil'))/1000:0,mbps:Number(v('fwMbps')),limit:Number(v('fwLimit'))};
    };
    const update = ev => {
      const k=v('fwKind'), web=['http','https'].includes(k), named=web||['tls','rdg'].includes(k), raw=k==='ip';
      if (ev?.target.id==='fwKind') {
        set('fwExt',forwardKinds[k][1] || '');set('fwTo',forwardKinds[k][2] || '');
        set('fwProto',k==='rdp'?'both':k==='wg'?'udp':'tcp');
        if (['rdp','ssh','ip'].includes(k) || k!=='https' && ['login','selected'].includes(v('fwAccess'))) set('fwAccess','ip');
      }
      if (ev?.target.id==='fwBackend' && ['80','443',''].includes(v('fwTo'))) set('fwTo',v('fwBackend')==='https'?443:80);
      if (ev?.target.id==='fwDomain') set('fwCert','');
      show('fwDomain',named);show('fwExt',!raw);show('fwNumber',raw);show('fwProto',['rdp','ssh','wg'].includes(k));
      const manual = $('#fwTarget option[value=""]');
      manual.disabled = raw;
      if (raw && !v('fwTarget') && pcs.length) set('fwTarget',pcs[0][0]);
      show('fwTo',!raw);show('fwIP',!raw&&!v('fwTarget')); show('fwBackend',web);
      show('fwCert',k==='https');show('fwDNS',named);show('fwRewrite',web);show('fwRedirect',k==='https');
      for (const opt of $('#fwAccess').options) opt.disabled=raw?opt.value!=='ip':k!=='https'&&['selected','login'].includes(opt.value);
      show('fwLoginIP',['login','selected'].includes(v('fwAccess')));show('fwSources',v('fwAccess')==='ip');show('fwACL',v('fwAccess')==='selected');
      chooseDevice();
      const rule=read(), name=rule.domain.split('.')[0];
      $('#fwNames').innerHTML=opts((f.zones||[]).map(z=>[name+'.'+z,z]),'');
      $('#fwHint').textContent=({rdp:'Каждому компьютеру нужен отдельный внешний порт. Ограничьте доступ по IP.',rdg:'Нужен настроенный RD Gateway на стороне абонента.',tls:'Сертификат на устройстве. Клиент должен передавать имя сервера (SNI).',https:'Сертификат на ноде. Вход в loft можно включить ниже.',ip:'Нужен клиент L3 с TUN и один внешний IP источника.'})[k]||'';
      $('#fwHint').hidden=!$('#fwHint').textContent;
      const needDevice = !$('#fwDevices').hidden && !rule.device;
      $('#fwSave').disabled = !!needDevice || !!L.fwSaving;
      $('#fwPreview').textContent=fwEntry(rule)+' → '+(needDevice?'Выберите устройство':fwDest(rule));
      $('#fwErr').hidden=true;
    };
    $('#dlgRoot .dlg-body').oninput=update;update();
    $('#fwSave').onclick=async ev=>{
      const btn=ev.currentTarget, rule=read();
      const reject = text => { $('#fwErr').textContent=text; $('#fwErr').hidden=false; };
      if (!$('#fwDevices').hidden && !rule.device) return reject('Выберите устройство');
      if (rule.access==='selected' && !rule.users.length && !rule.roles.length) return reject('Выберите пользователя или роль');
      if (rule.access==='ip' && !rule.sources.length) return reject('Укажите IP или подсеть источника');
      if (rule.kind!=='ip'&&(!/^\d{1,5}([-–]\d{1,5})?$/.test(v('fwExt'))||!rule.to||rule.last&&rule.last<rule.from)){
        return reject('Проверьте порты');
      }
      btn.disabled=true;btn.textContent='Сохраняю…';
      await fwStore({rule},t.base);btn.disabled=false;btn.textContent='Сохранить';
    };
    if (!nw) $('#fwRemove').onclick=()=>{
      dialog('Удалить правило?',esc(fwEntry(r))+' → '+esc(fwDest(r)),'','<button class="btn danger" id="fwDelete">Удалить</button><button class="btn" onclick="closeDlg()">Отмена</button>');
      $('#fwDelete').onclick=()=>fwStore({delete:r.id},t.base);
    };
  };

  /* boot: only when served by loft-panel */
  // The inline loader remains usable even if live.js or the first API read
  // fails. Only reveal the application after the sample data was replaced.
  async function boot() {
    try {
      await boot0();
      window.loftBoot?.ready();
    } catch (e) {
      window.loftBoot?.fail();
      console.error(e);
    }
  }
  async function boot0() {
    L.want = location.hash.slice(1);
    if (location.protocol === 'file:') return;
    let st;
    for (let attempt = 0; ; attempt++) {
      try {
        st = await api('GET', '/api/state');
        if (typeof st?.setup !== 'boolean') throw new Error('Invalid panel state');
        break;
      } catch (e) {
        if (attempt || (e.status && e.status < 500)) throw e;
        await sleep(500);
      }
    }
    wrapViews();
    S.ver = st.version || '';
    if (window.I18N) await I18N.def(st.lang); // the panel's language until this browser picks one
    showHost();
    if (st.setup) { S.wz.step = 1; settle('setup'); render(); return; }
    if (location.hash.startsWith('#invite/')) { startInvite(location.hash.slice(8)); return; }
    if (!st.me) { settle('login'); render(); return; }
    if (location.hash === '#setup' || location.hash === '#login') settle('main');
    await signedIn(st.me, st);
  }
  boot();
})();
