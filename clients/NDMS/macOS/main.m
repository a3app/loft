#import <Cocoa/Cocoa.h>
#import "Discovery.h"
#import "WebInstall.h"
#import <WebKit/WebKit.h>

static NSArray *gateways(NSString *table) {
    NSMutableOrderedSet *result = [NSMutableOrderedSet orderedSet];
    for (NSString *row in [table componentsSeparatedByString:@"\n"]) {
        NSScanner *scanner = [NSScanner scannerWithString:row];
        NSString *dest, *gateway, *flags;
        NSCharacterSet *spaces = NSCharacterSet.whitespaceCharacterSet;
        if ([scanner scanUpToCharactersFromSet:spaces intoString:&dest] &&
            [scanner scanUpToCharactersFromSet:spaces intoString:&gateway] &&
            [scanner scanUpToCharactersFromSet:spaces intoString:&flags] &&
            [dest isEqual:@"default"] && [flags containsString:@"G"] && localIP(gateway))
            [result addObject:gateway];
    }
    return result.array;
}

#ifdef TEST
int main(void) {
    @autoreleasepool {
        assert([routerBrand(@"kn-1234.local.") isEqual:@"KN-1234"]);
        assert([routerBrand(@"Keenetic Giga") isEqual:@"Keenetic"]);
        assert(!routerBrand(@"printer.local."));
        NSString *reply = @"HTTP/1.1 200 OK\r\nST: urn:schemas-upnp-org:device:InternetGatewayDevice:1\r\n";
        assert([gatewayReply(reply) isEqual:@"Шлюз UPnP"]);
        assert([gatewayReply([reply stringByAppendingString:@"SERVER: KeeneticOS"]) isEqual:@"Keenetic"]);
        assert(!gatewayReply(@"HTTP/1.1 200 OK\r\nSERVER: Keenetic"));
        assert([RouterOrigin(@" 192.168.1.1 ").absoluteString isEqual:@"http://192.168.1.1"]);
        assert([RouterOrigin(@"router.example.org:8443/apps").absoluteString isEqual:@"https://router.example.org:8443"]);
        assert(!RouterOrigin(@"http://router.example.org") && !RouterOrigin(@"https://other@router.example.org"));
        assert(!RouterOrigin(@"file:///etc/hosts") && !RouterOrigin(@"host:70000"));
        assert(localIP(@"172.31.0.1") && localIP(@"10.1.1.1"));
        assert(!localIP(@"172.32.0.1") && !localIP(@"10.0.0.1;exit"));
        NSArray *items = gateways(@"default 192.168.1.1 UGSc en0\ndefault 192.168.1.1 UG en1\n10 10.1.1.1 UG en0\ndefault link#4 UCS en1");
        assert(items.count == 1 && [items.firstObject isEqual:@"192.168.1.1"]);
    }
}
#else
@interface Wizard : NSObject <NSApplicationDelegate, WKNavigationDelegate>
@property(strong) NSWindow *window;
@property(strong) NSTextField *host;
@property(strong) NSPopUpButton *routers;
@property(strong) Discovery *discovery;
@property(strong) NSMutableDictionary<NSString *, NSString *> *devices;
@property(strong) NSTextField *port, *status, *titleText, *detail;
@property(strong) NSButton *next, *refresh;
@property(strong) NSTask *task;
@property(strong) NSFileHandle *writer;
@property(strong) NSTextField *login, *steps;
@property(strong) NSSecureTextField *password;
@property(strong) NSPopUpButton *choices;
@property(strong) NSProgressIndicator *spinner;
@property(strong) NSArray<NSView *> *firstPage;
@property(strong) WKWebView *panel;
@property(strong) WebInstall *web;
@property(strong) NSSegmentedControl *method;
@property(strong) NSTextField *portLabel;

@end

@implementation Wizard
- (NSTextField *)label:(NSString *)text y:(int)y height:(int)h size:(int)size {
    NSTextField *label = [NSTextField wrappingLabelWithString:text];
    label.frame = NSMakeRect(32,y,496,h);
    label.font = [NSFont systemFontOfSize:size weight:size > 16 ? NSFontWeightSemibold : NSFontWeightRegular];
    [self.window.contentView addSubview:label];
    return label;
}
- (NSButton *)button:(NSString *)text action:(SEL)action x:(int)x {
    NSButton *b = [NSButton buttonWithTitle:text target:self action:action];
    b.frame = NSMakeRect(x,20,180,34);
    [self.window.contentView addSubview:b];
    return b;
}
- (void)applicationDidFinishLaunching:(NSNotification *)note {
    NSMenu *bar = [NSMenu new];
    NSMenuItem *appMenu = [bar addItemWithTitle:@"" action:NULL keyEquivalent:@""];
    appMenu.submenu = [[NSMenu alloc] initWithTitle:@"Loft"];
    [appMenu.submenu addItemWithTitle:@"Завершить Loft Keenetic" action:@selector(terminate:) keyEquivalent:@"q"];
    NSMenuItem *edit = [bar addItemWithTitle:@"Правка" action:NULL keyEquivalent:@""];
    edit.submenu = [[NSMenu alloc] initWithTitle:@"Правка"];
    [edit.submenu addItemWithTitle:@"Вырезать" action:@selector(cut:) keyEquivalent:@"x"];
    [edit.submenu addItemWithTitle:@"Скопировать" action:@selector(copy:) keyEquivalent:@"c"];
    [edit.submenu addItemWithTitle:@"Вставить" action:@selector(paste:) keyEquivalent:@"v"];
    [edit.submenu addItemWithTitle:@"Выбрать всё" action:@selector(selectAll:) keyEquivalent:@"a"];
    NSApp.mainMenu = bar;
    self.window = [[NSWindow alloc] initWithContentRect:NSMakeRect(0,0,560,510)
        styleMask:NSWindowStyleMaskTitled|NSWindowStyleMaskClosable|NSWindowStyleMaskMiniaturizable
        backing:NSBackingStoreBuffered defer:NO];
    self.window.releasedWhenClosed = NO;
    self.window.title = @"Loft для Keenetic";
    self.steps = [self label:@"" y:461 height:22 size:13];
    self.steps.textColor = NSColor.secondaryLabelColor;
    self.titleText = [self label:@"" y:397 height:36 size:25];
    self.detail = [self label:@"" y:312 height:75 size:14];
    self.method = [NSSegmentedControl segmentedControlWithLabels:@[@"Через SSH", @"Через веб-панель"] trackingMode:NSSegmentSwitchTrackingSelectOne target:self action:@selector(methodChanged:)];
    self.method.frame = NSMakeRect(29,352,502,31);
    self.method.selectedSegment = 1;
    [self.window.contentView addSubview:self.method];
    self.routers = [[NSPopUpButton alloc] initWithFrame:NSMakeRect(28,255,503,32) pullsDown:NO];
    self.routers.target = self;
    self.routers.action = @selector(choose:);
    [self.window.contentView addSubview:self.routers];
    NSTextField *ipLabel = [self label:@"Адрес роутера" y:214 height:22 size:13];
    NSTextField *p = [self label:@"Порт SSH" y:214 height:22 size:13];
    p.frame = NSMakeRect(414,214,110,22);
    self.host = [[NSTextField alloc] initWithFrame:NSMakeRect(32,181,358,25)];
    [NSNotificationCenter.defaultCenter addObserver:self selector:@selector(edited:) name:NSControlTextDidChangeNotification object:self.host];
    self.port = [[NSTextField alloc] initWithFrame:NSMakeRect(414,181,110,25)];
    self.port.stringValue = @"222";
    [self.window.contentView addSubview:self.host];
    [self.window.contentView addSubview:self.port];
    self.portLabel = p;
    self.firstPage = @[self.method,self.routers,ipLabel,p,self.host,self.port];
    self.login = [[NSTextField alloc] initWithFrame:NSMakeRect(32,222,496,28)];
    self.login.placeholderString = @"Имя администратора";
    self.login.stringValue = @"admin";
    self.password = [[NSSecureTextField alloc] initWithFrame:NSMakeRect(32,176,496,28)];
    self.choices = [[NSPopUpButton alloc] initWithFrame:NSMakeRect(29,200,502,32) pullsDown:NO];
    self.spinner = [[NSProgressIndicator alloc] initWithFrame:NSMakeRect(32,224,496,18)];
    self.spinner.indeterminate = YES;
    for (NSView *v in @[self.login,self.password,self.choices,self.spinner]) [self.window.contentView addSubview:v];
    self.status = [self label:@"" y:65 height:99 size:14];
    self.status.textColor = NSColor.secondaryLabelColor;
    self.refresh = [self button:@"Обновить список" action:@selector(scan:) x:24];
    self.next = [self button:@"Продолжить" action:@selector(start:) x:355];
    self.next.keyEquivalent = @"\r";
#ifdef UI_TEST
    [self page:1];
    [self methodChanged:nil];
    return;
#endif
    [self scan:nil];
    [self.window center];
    [self.window makeKeyAndOrderFront:nil];
    [NSApp activateIgnoringOtherApps:YES];
}
- (BOOL)applicationShouldTerminateAfterLastWindowClosed:(NSApplication *)app { return YES; }
- (void)edited:(id)sender {
    [self.routers selectItemAtIndex:0];
}
- (void)choose:(id)sender {
    self.host.stringValue = self.routers.selectedItem.representedObject ?: @"";
    if (!self.host.stringValue.length) [self.window makeFirstResponder:self.host];
}
- (void)addRouter:(NSString *)ip label:(NSString *)label {
    NSString *old = self.devices[ip];
    if (old && (routerBrand(old) || !routerBrand(label))) return;
    self.devices[ip] = label;
    NSMenuItem *item = [self.routers itemAtIndex:0];
    for (NSMenuItem *candidate in self.routers.itemArray)
        if ([candidate.representedObject isEqual:ip]) item = candidate;
    if (!item.representedObject) {
        [self.routers addItemWithTitle:ip];
        item = self.routers.lastItem;
        item.representedObject = ip;
    }
    item.title = [NSString stringWithFormat:@"%@   ·   %@",label,ip];
    [self.routers itemAtIndex:0].title = [NSString stringWithFormat:@"Ввести адрес вручную или выбрать из списка (%lu)", (unsigned long)self.devices.count];
    if ([self.host.stringValue isEqual:ip]) [self.routers selectItem:item];
}
- (void)methodChanged:(id)sender {
    BOOL web = self.method.selectedSegment == 1;
    self.port.hidden = self.portLabel.hidden = web;
    self.host.frame = NSMakeRect(32,181,web ? 496 : 358,25);
    self.host.placeholderString = web ? @"192.168.1.1 или router.netcraze.pro" : @"192.168.1.1";
    self.detail.frame = NSMakeRect(32,288,496,60);
    self.detail.stringValue = web ? @"Укажите IP или домен роутера. Войдите в панель администратора в этом окне. Подключение по SSH не потребуется." :
        @"Подключите Mac к сети роутера. Оставьте порт 222, если вы его не меняли.";
    self.next.title = web ? @"Продолжить" : @"Подключиться";
}
- (void)scan:(id)sender {
    [self.web stop];
    self.web = nil;
    [self stopHelper];
    [self page:1];
    self.window.title = @"Loft для Keenetic";
    self.refresh.action = @selector(scan:);
    self.refresh.enabled = YES;
    self.refresh.hidden = NO;
    self.next.hidden = NO;
    self.host.enabled = self.port.enabled = YES;
    self.titleText.stringValue = @"Выберите роутер";

    self.refresh.title = @"Обновить список";
    self.next.title = @"Продолжить";
    self.next.action = @selector(start:);
    self.next.enabled = YES;
    NSTask *task = [NSTask new];
    task.launchPath = @"/usr/sbin/netstat";
    task.arguments = @[@"-rn", @"-f", @"inet"];
    NSPipe *pipe = [NSPipe pipe];
    task.standardOutput = pipe;
    NSString *table = @"";
    if ([task launchAndReturnError:NULL]) {
        table = [[NSString alloc] initWithData:pipe.fileHandleForReading.readDataToEndOfFile encoding:NSUTF8StringEncoding];
        [task waitUntilExit];
    }
    [self.discovery stop];
    self.discovery = [Discovery new];
    self.devices = [NSMutableDictionary dictionary];
    self.routers.enabled = YES;
    [self.routers removeAllItems];
    [self.routers addItemWithTitle:@"Ввести адрес вручную"];
    [self methodChanged:nil];
    NSArray *addresses = gateways(table);
    if (!self.host.stringValue.length && addresses.count == 1) self.host.stringValue = addresses.firstObject;
    for (NSString *ip in addresses) [self addRouter:ip label:@"Шлюз Mac"];
    self.status.stringValue = @"Поиск через Bonjour и UPnP… Откройте список выше или введите IP вручную. Разрешите доступ к локальной сети, если macOS запросит его.";
    __weak Wizard *owner = self;
    [self.discovery start:^(NSString *ip, NSString *label) {
        [owner addRouter:ip label:label];
    }];
    Discovery *session = self.discovery;
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 7*NSEC_PER_SEC), dispatch_get_main_queue(), ^{
        if (owner.discovery != session) return;
        [session stop];
        owner.status.stringValue = owner.devices.count ?
            [NSString stringWithFormat:@"Адресов в списке: %lu. Марка указана по сетевому имени. У остальных шлюзов марка неизвестна. Выберите устройство или введите IP вручную.", (unsigned long)owner.devices.count] :
            @"Роутеры не найдены. Проверьте доступ к локальной сети и повторите поиск или введите IP вручную.";
    });
}
- (void)start:(id)sender {
    [self.discovery stop];
    self.discovery = nil;
    NSInteger port = self.port.integerValue;
    NSString *ip = self.host.stringValue;
    if (self.method.selectedSegment == 1) {
        NSURL *origin = RouterOrigin(ip);
        if (!origin) {
            self.status.stringValue = @"Укажите локальный IPv4 или домен HTTPS без логина, пароля и параметров.";
            return;
        }
        self.host.stringValue = [origin.scheme isEqual:@"http"] && !origin.port ? origin.host : origin.absoluteString;
        [self render:@{@"Step":@2,@"Kind":@"confirm",@"Title":@"Установка через веб-панель",
            @"Detail":[NSString stringWithFormat:@"Роутер   %@\n\nПосле входа мастер проверит OPKG, при необходимости установит Entware во встроенную память и добавит Loft в веб-панель роутера.",origin.absoluteString],
            @"Button":@"Войти и установить"}];
        self.status.stringValue = @"Службы Entware временно остановятся. В новой установке Entware появится служба SSH. Мастер не открывает её для доступа из интернета.";
        self.next.action = @selector(startWeb:);
        return;
    }
    if (!localIP(ip) || port < 1 || port > 65535 || ![self.port.stringValue isEqual:@(port).stringValue]) {
        self.status.stringValue = @"Введите частный IPv4 (10.x, 172.16–31.x или 192.168.x) и порт от 1 до 65535.";
        return;
    }
    [self render:@{@"Step":@2,@"Kind":@"busy",@"Title":@"Подключаемся",@"Detail":ip}];
    NSTask *task = [NSTask new];
    self.task = task;
    task.launchPath = [NSBundle.mainBundle.executablePath.stringByDeletingLastPathComponent stringByAppendingPathComponent:@"Setup"];
    NSPipe *inPipe = [NSPipe pipe], *outPipe = [NSPipe pipe];
    task.standardInput = inPipe;
    task.standardOutput = outPipe;
    self.writer = inPipe.fileHandleForWriting;
    if (![task launchAndReturnError:NULL]) { [self disconnected]; return; }
    [self send:@{@"Host":ip,@"Port":@(port),@"Version":[NSBundle.mainBundle objectForInfoDictionaryKey:@"CFBundleShortVersionString"]}];
    dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INITIATED,0), ^{
        NSMutableData *buffer = [NSMutableData data];
        NSFileHandle *stream = outPipe.fileHandleForReading;
        while (YES) {
            NSData *chunk = stream.availableData;
            if (!chunk.length) break;
            [buffer appendData:chunk];
            NSRange end;
            while ((end = [buffer rangeOfData:[NSData dataWithBytes:"\n" length:1] options:0 range:NSMakeRange(0,buffer.length)]).location != NSNotFound) {
                NSData *line = [buffer subdataWithRange:NSMakeRange(0,end.location)];
                [buffer replaceBytesInRange:NSMakeRange(0,end.location+1) withBytes:NULL length:0];
                NSDictionary *event = [NSJSONSerialization JSONObjectWithData:line options:0 error:NULL];
                dispatch_async(dispatch_get_main_queue(), ^{
                    if (self.task == task && event) [self render:event];
                });
            }
        }
        dispatch_async(dispatch_get_main_queue(), ^{
            if (self.task == task) [self disconnected];
        });
    });
}
- (void)startWeb:(id)sender {
    NSURL *origin = RouterOrigin(self.host.stringValue);
    if (!origin) { [self scan:nil]; return; }
    [self.web stop];
    self.web = [WebInstall new];
    __weak Wizard *owner = self;
    self.web.update = ^(NSString *state, NSString *message) {
        [owner webState:state message:message];
    };
    [self.web start:origin];
    self.status.stringValue = @"";
    self.web.view.frame = NSMakeRect(0,68,560,442);
    [self.window.contentView addSubview:self.web.view];
    self.next.hidden = YES;
    self.refresh.enabled = YES;
    self.window.title = [@"Вход  ·  " stringByAppendingString:origin.host];
}
- (void)webState:(NSString *)state message:(NSString *)message {
    self.web.view.hidden = YES;
    if ([state isEqual:@"error"]) {
        [self.web stop];
        self.web = nil;
        [self render:@{@"Kind":@"error",@"Title":@"Проверьте роутер",@"Detail":message}];
    } else if ([state isEqual:@"done"]) {
        [self render:@{@"Step":@4,@"Kind":@"done",@"Title":@"Loft запущен",@"Detail":message}];
    } else {
        BOOL installing = self.web.installing;
        [self render:@{@"Step":installing ? @3 : @2,@"Kind":@"busy",
            @"Title":installing ? @"Установка Loft" : @"Подготовка роутера",@"Detail":message}];
        self.status.stringValue = @"Не закрывайте мастер. Соединение с облачной панелью может занять несколько минут.";
    }
}
- (void)stopHelper {
    [self.writer closeFile];
    self.writer = nil;
    if (self.task.running) [self.task terminate];
    self.task = nil;
    self.password.stringValue = @"";
}
- (void)applicationWillTerminate:(NSNotification *)note { [self.web stop]; [self stopHelper]; }
- (void)page:(NSInteger)step {
    for (NSView *view in self.firstPage) view.hidden = step != 1;
    self.detail.frame = step == 1 ? NSMakeRect(32,312,496,75) : NSMakeRect(32,254,496,128);
    self.login.hidden = self.password.hidden = self.choices.hidden = YES;
    self.spinner.hidden = YES;
    [self.spinner stopAnimation:nil];
    self.status.stringValue = @"";
    if (step > 0) {
        NSArray *names = @[@"Роутер",@"Подготовка",@"Установка",@"Готово"];
        NSMutableArray *titles = [NSMutableArray array];
        for (NSInteger i=1;i<=4;i++) {
            NSString *mark = i<step ? @"✓" : (i==step ? @"●" : @"○");
            [titles addObject:[NSString stringWithFormat:@"%@  %@",mark,names[i-1]]];
        }
        self.steps.stringValue = [titles componentsJoinedByString:@"      "];
    }
}
- (void)send:(NSDictionary *)answer {
    [self.window makeFirstResponder:nil];
    self.password.stringValue = @"";
    self.next.enabled = self.refresh.enabled = NO;
    NSMutableData *data = [[NSJSONSerialization dataWithJSONObject:answer options:0 error:NULL] mutableCopy];
    [data appendBytes:"\n" length:1];
    @try { [self.writer writeData:data]; }
    @catch (NSException *exception) { [self disconnected]; }
}
- (void)submit:(id)sender {
    if (!self.password.hidden && !self.password.stringValue.length) {
        self.status.stringValue = @"Введите пароль, чтобы продолжить.";
        return;
    }
    if (!self.choices.hidden && self.choices.indexOfSelectedItem < 1) {
        self.status.stringValue = @"Выберите вариант из списка.";
        return;
    }
    [self send:@{@"User":self.login.stringValue, @"Password":self.password.stringValue,
                 @"Choice":self.choices.titleOfSelectedItem ?: @""}];
}
- (void)disconnected {
    [self render:@{@"Kind":@"error",@"Title":@"Проверка прервалась",
                   @"Detail":@"Не удалось получить ответ от установщика. Проверьте соединение и повторите попытку."}];
}
- (void)render:(NSDictionary *)event {
    NSInteger step = [event[@"Step"] integerValue];
    [self page:step];
    if (step > 1) self.window.title = [@"Loft для Keenetic  ·  " stringByAppendingString:self.host.stringValue];
    NSString *kind = event[@"Kind"];
    self.titleText.stringValue = event[@"Title"];
    self.detail.stringValue = event[@"Detail"];
    self.refresh.title = @"Назад";
    self.refresh.action = @selector(scan:);
    self.refresh.enabled = YES;
    self.next.enabled = YES;
    self.next.hidden = NO;
    self.next.action = @selector(submit:);
    self.next.title = event[@"Button"] ?: @"";
    if ([kind isEqual:@"busy"]) {
        self.next.hidden = YES;
        self.refresh.enabled = NO;
        self.spinner.hidden = NO;
        [self.spinner startAnimation:nil];
    } else if ([kind isEqual:@"admin"] || [kind isEqual:@"password"]) {
        self.login.hidden = ![kind isEqual:@"admin"];
        self.password.hidden = NO;
        self.password.placeholderString = self.login.hidden ? @"Пароль Entware (root)" : @"Пароль администратора Keenetic";
        self.status.stringValue = @"Мастер не сохраняет пароль на Mac.";
        [self.window makeFirstResponder:self.password];
    } else if ([kind isEqual:@"choice"]) {
        self.choices.hidden = NO;
        [self.choices removeAllItems];
        [self.choices addItemWithTitle:@"Выберите из списка…"];
        [self.choices addItemsWithTitles:event[@"Choices"]];
    } else if ([kind isEqual:@"error"] || [kind isEqual:@"done"]) {
        self.task = nil;
        [self stopHelper];
        BOOL done = [kind isEqual:@"done"];
        self.next.title = done ? @"Настроить Loft" : @"Повторить";
        self.next.action = done ? @selector(openPanel:) : @selector(start:);
        if (done) {
            self.refresh.title = @"Завершить";
            self.refresh.action = @selector(finish:);
        }
    }
}
- (void)finish:(id)sender { [self.window close]; }
- (void)openPanel:(id)sender {
    if (self.web) {
        self.web.view.hidden = NO;
        self.next.hidden = YES;
        self.refresh.title = @"Завершить";
        [self.web openPanel];
        return;
    }
    if (!self.panel) {
        for (NSView *v in self.window.contentView.subviews) v.hidden = YES;
        WKWebViewConfiguration *config = [WKWebViewConfiguration new];
        config.websiteDataStore = WKWebsiteDataStore.nonPersistentDataStore;
        self.panel = [[WKWebView alloc] initWithFrame:NSMakeRect(0,65,560,445) configuration:config];
        self.panel.navigationDelegate = self;
        [self.window.contentView addSubview:self.panel];
        self.refresh.hidden = self.next.hidden = NO;
        self.next.title = @"Вернуться в Loft";
        self.next.toolTip = @"После входа в Keenetic нажмите, чтобы открыть панель Loft";
    }
    NSString *url = [NSString stringWithFormat:@"http://%@:8090/",self.host.stringValue];
    [self.panel loadRequest:[NSURLRequest requestWithURL:[NSURL URLWithString:url]]];
}
- (void)webView:(WKWebView *)webView decidePolicyForNavigationAction:(WKNavigationAction *)action
 decisionHandler:(void (^)(WKNavigationActionPolicy))handler {
    NSURL *url = action.request.URL;
    BOOL allowed = [url.absoluteString isEqual:@"about:blank"] || ([url.host isEqual:self.host.stringValue] && ( [url.scheme isEqual:@"http"] || [url.scheme isEqual:@"https"] ));
    handler(allowed ? WKNavigationActionPolicyAllow : WKNavigationActionPolicyCancel);
}
- (void)webView:(WKWebView *)webView didFailProvisionalNavigation:(WKNavigation *)navigation withError:(NSError *)error {
    if (error.code == NSURLErrorCancelled) return;
    [webView loadHTMLString:@"<meta charset=utf-8><p style='font:16px system-ui;padding:32px'>Панель пока недоступна. Проверьте подключение к сети роутера и нажмите «Вернуться в Loft».</p>" baseURL:nil];
}
@end

int main(void) {
    @autoreleasepool {
        NSApplication *app = NSApplication.sharedApplication;
        static Wizard *wizard;
        wizard = [Wizard new];
#ifdef UI_TEST
        [wizard applicationDidFinishLaunching:[NSNotification notificationWithName:NSApplicationDidFinishLaunchingNotification object:app]];
        assert(!wizard.host.hidden && wizard.password.hidden && wizard.port.hidden);
        wizard.host.stringValue = @"router.example.org";
        [wizard start:nil];
        assert(wizard.next.action == @selector(startWeb:) && wizard.method.hidden);
        [wizard page:1];
        wizard.method.selectedSegment = 0;
        [wizard methodChanged:nil];
        assert(!wizard.port.hidden);
        for (NSString *kind in @[@"busy",@"admin",@"password",@"choice",@"confirm",@"error",@"done"]) {
            [wizard render:@{@"Step":@2, @"Kind":kind, @"Title":@"Test", @"Detail":@"Test",
                             @"Choices":@[@"USB"],@"Button":@"OK"}];
            assert(wizard.host.hidden);
            assert(wizard.next.hidden == [kind isEqual:@"busy"]);
            assert(wizard.login.hidden != [kind isEqual:@"admin"]);
            assert(wizard.password.hidden != ([kind isEqual:@"password"] || [kind isEqual:@"admin"]));
            assert(wizard.choices.hidden != [kind isEqual:@"choice"]);
        }
        assert(wizard.next.action == @selector(openPanel:));
        puts("Wizard UI checks passed");
        return 0;
#endif
        app.delegate = wizard;
        [app setActivationPolicy:NSApplicationActivationPolicyRegular];
        [app run];
    }
}
#endif
