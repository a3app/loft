#import <arpa/inet.h>
#import "WebInstall.h"
#import "Discovery.h"
#import <CommonCrypto/CommonDigest.h>

NSURL *RouterOrigin(NSString *address) {
    NSString *s = [address stringByTrimmingCharactersInSet:NSCharacterSet.whitespaceAndNewlineCharacterSet];
    if (!s.length || [s rangeOfCharacterFromSet:[NSCharacterSet characterSetWithCharactersInString:@"@?#%\\"]].location != NSNotFound) return nil;
    if (![s containsString:@"://"]) {
        BOOL local = localIP([s componentsSeparatedByCharactersInSet:[NSCharacterSet characterSetWithCharactersInString:@":/"]].firstObject);
        s = [(local ? @"http://" : @"https://") stringByAppendingString:s];
    }
    NSURLComponents *c = [NSURLComponents componentsWithString:s];
    NSString *host = c.host.lowercaseString;
    if (!host.length || host.length>253 || c.user || c.password || (c.port && (c.port.integerValue<1 || c.port.integerValue>65535))) return nil;
    if (![c.scheme.lowercaseString isEqual:@"https"] && !([c.scheme.lowercaseString isEqual:@"http"] && localIP(host))) return nil;
    if (!localIP(host)) {
        NSPredicate *domain = [NSPredicate predicateWithFormat:@"SELF MATCHES %@",@"([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\\.)+[a-z]{2,63}"];
        struct in_addr ip;
        if (![domain evaluateWithObject:host] && inet_pton(AF_INET,host.UTF8String,&ip)!=1) return nil;
    }
    c.path = @"";
    return c.URL;
}

@interface WebInstall ()
@property(nonatomic,strong) WKWebView *view;
@property(strong) NSURL *origin;
@property(copy) NSString *phase, *source, *arch, *version, *lastState;
@property(strong) NSDate *deadline;
@property(strong) NSTimer *timer;
@property BOOL pending, offered;
@end

@implementation WebInstall
- (BOOL)installing { return [self.phase isEqual:@"upload"]; }
- (BOOL)matches:(NSURL *)url {
    return [url.host.lowercaseString isEqual:self.origin.host.lowercaseString] &&
        [url.scheme isEqual:self.origin.scheme] && url.port.integerValue == self.origin.port.integerValue && !url.user && !url.password;
}
- (void)start:(NSURL *)origin {
    self.origin = origin;
    self.version = [NSBundle.mainBundle objectForInfoDictionaryKey:@"CFBundleShortVersionString"];
    self.source = [NSString stringWithContentsOfURL:[NSBundle.mainBundle URLForResource:@"web-install" withExtension:@"js"] encoding:NSUTF8StringEncoding error:NULL];
    WKWebViewConfiguration *config = [WKWebViewConfiguration new];
    config.websiteDataStore = WKWebsiteDataStore.nonPersistentDataStore;
    self.view = [[WKWebView alloc] initWithFrame:NSMakeRect(0,0,560,440) configuration:config];
    self.view.navigationDelegate = self;
    self.view.UIDelegate = self;
    [self load:@"login" path:@"/opkg" seconds:600];
    self.timer = [NSTimer scheduledTimerWithTimeInterval:0.8 target:self selector:@selector(tick:) userInfo:nil repeats:YES];
}
- (void)stop {
    [self.timer invalidate];
    self.timer = nil;
    self.phase = nil;
    self.view.navigationDelegate = nil;
    self.view.UIDelegate = nil;
    [self.view stopLoading];
    [self.view removeFromSuperview];
}
- (void)load:(NSString *)phase path:(NSString *)path seconds:(int)seconds {
    self.phase = phase;
    self.deadline = [NSDate dateWithTimeIntervalSinceNow:seconds];
    [self.view loadRequest:[NSURLRequest requestWithURL:[self.origin URLByAppendingPathComponent:path]]];
}
- (void)openPanel {
    [self.view loadRequest:[NSURLRequest requestWithURL:[self.origin URLByAppendingPathComponent:@"apps/loft" isDirectory:YES]]];
}
- (void)finish:(NSString *)state message:(NSString *)message {
    [self.timer invalidate];
    self.timer = nil;
    self.phase = nil;
    self.update(state,message);
}
- (NSURL *)archive {
    if (![@[@"aarch64",@"mipsel",@"armv7"] containsObject:self.arch]) return nil;
    NSString *name = [NSString stringWithFormat:@"loft-ndms-%@-%@",self.version,self.arch];
    NSURL *url = [NSBundle.mainBundle URLForResource:name withExtension:@"tar.gz"];
    if (!url) return nil;
    NSData *data = [NSData dataWithContentsOfURL:url];
    NSString *sum = [NSString stringWithContentsOfURL:[url URLByAppendingPathExtension:@"sha256"] encoding:NSUTF8StringEncoding error:NULL];
    if (!data.length || !sum.length) return nil;
    unsigned char digest[CC_SHA256_DIGEST_LENGTH];
    CC_SHA256(data.bytes,(CC_LONG)data.length,digest);
    NSMutableString *hex = [NSMutableString string];
    for (int i=0;i<CC_SHA256_DIGEST_LENGTH;i++) [hex appendFormat:@"%02x",digest[i]];
    return [sum hasPrefix:[hex stringByAppendingString:@"  "]] ? url : nil;
}
- (void)tick:(NSTimer *)timer {
    if (self.deadline.timeIntervalSinceNow<0) {
        [self finish:@"error" message:@"Нет подтверждения от роутера. Проверьте сеть и журнал OPKG перед повторной установкой."];
        return;
    }
    if (self.pending || self.view.loading || ![self matches:self.view.URL]) return;
    if ([self.phase isEqual:@"upload"] && ![self.view.URL.path isEqual:@"/storages-and-devices/storage/internal"]) {
        [self finish:@"error" message:@"Файловый менеджер недоступен. Проверьте права администратора и войдите повторно."];
        return;
    }
    self.pending = YES;
    NSString *script = [NSString stringWithFormat:@"(%@)('%@','%@','%@')", self.source, self.phase,self.arch ?: @"",self.version];
    [self.view evaluateJavaScript:script completionHandler:^(id result, NSError *error) {
        self.pending = NO;
        if (!self.phase) return;
        if (error || ![result isKindOfClass:NSDictionary.class]) {
            if (!self.view.loading) [self finish:@"error" message:@"Веб-интерфейс роутера не ответил. Проверьте поддержку NDMS 5 и права администратора."];
            return;
        }
        [self receive:result];
    }];
}
- (void)receive:(NSDictionary *)r {
    NSString *state = r[@"state"], *message = r[@"message"] ?: @"";
    if ([state isEqual:@"error"] || [state isEqual:@"done"]) {
        [self finish:state message:message]; return;
    }
    if ([state isEqual:@"opkg"]) {
        [self load:@"inspect" path:@"/opkg" seconds:90];
    } else if ([state isEqual:@"files"]) {
        self.arch = r[@"arch"];
        if (![self archive]) { [self finish:@"error" message:@"Не удалось проверить архив Loft для этого роутера."]; return; }
        [self load:@"upload" path:@"/storages-and-devices/storage/internal" seconds:720];
    } else if ([state isEqual:@"bootstrap"]) {
        self.arch = r[@"arch"];
        if (![self archive]) { [self finish:@"error" message:@"Не удалось проверить архив Loft."]; return; }
        self.phase = @"bootstrap";
        self.deadline = [NSDate dateWithTimeIntervalSinceNow:600];
    } else if ([state isEqual:@"recheck"]) {
        self.phase = @"checkDisk";
        [self.view reload];
    }
    if (message.length && ![self.lastState isEqual:message]) {
        self.lastState = message;
        self.update(state,message);
    }
}
- (void)webView:(WKWebView *)webView runOpenPanelWithParameters:(WKOpenPanelParameters *)parameters
 initiatedByFrame:(WKFrameInfo *)frame completionHandler:(void (^)(NSArray<NSURL *> *))completionHandler {
    NSURL *url = nil;
    if (!self.offered && [self.phase isEqual:@"upload"] && frame.mainFrame && [self matches:webView.URL] &&
        [webView.URL.path isEqual:@"/storages-and-devices/storage/internal"]) url = [self archive];
    if (url) self.offered = YES;
    completionHandler(url ? @[url] : nil);
}
- (void)webView:(WKWebView *)webView decidePolicyForNavigationAction:(WKNavigationAction *)action decisionHandler:(void (^)(WKNavigationActionPolicy))handler {
    handler([self matches:action.request.URL] ? WKNavigationActionPolicyAllow : WKNavigationActionPolicyCancel);
}
- (void)webView:(WKWebView *)webView didFailProvisionalNavigation:(WKNavigation *)navigation withError:(NSError *)error {
    if (self.phase && error.code!=NSURLErrorCancelled) [self finish:@"error" message:@"Не удалось открыть панель. Проверьте адрес роутера и сертификат HTTPS."];
}
@end
