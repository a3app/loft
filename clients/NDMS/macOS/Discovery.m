#import "Discovery.h"
#import <arpa/inet.h>
#import <ifaddrs.h>
#import <net/if.h>
#import <poll.h>
#import <unistd.h>

BOOL localIP(NSString *value) {
    struct in_addr addr;
    if (!value.length || inet_pton(AF_INET, value.UTF8String, &addr) != 1) return NO;
    uint32_t ip = ntohl(addr.s_addr);
    return ip >> 24 == 10 || ip >> 20 == 0xac1 || ip >> 16 == 0xc0a8;
}

NSString *routerBrand(NSString *text) {
    if (!text.length) return nil;
    for (NSString *brand in @[@"Keenetic", @"Netcraze"]) {
        if ([text localizedCaseInsensitiveContainsString:brand]) return brand;
    }
    for (NSString *prefix in @[@"KN-", @"NC-"]) {
        NSString *pattern = [prefix stringByAppendingString:@"[0-9]{3,5}\\b"];
        NSRange range = [text rangeOfString:pattern options:NSRegularExpressionSearch|NSCaseInsensitiveSearch];
        if (range.location != NSNotFound) return [text substringWithRange:range].uppercaseString;
    }
    return nil;
}

NSString *gatewayReply(NSString *response) {
    if (![response hasPrefix:@"HTTP/1.1 200 "]) return nil;
    NSString *server = nil;
    BOOL gateway = NO;
    for (NSString *line in [response componentsSeparatedByString:@"\r\n"]) {
        NSString *key = line.lowercaseString;
        if ([key hasPrefix:@"st:"] && [key containsString:@"urn:schemas-upnp-org:device:internetgatewaydevice:"])
            gateway = YES;
        if ([key hasPrefix:@"server:"]) server = line;
    }
    return gateway ? (routerBrand(server) ?: @"Шлюз UPnP") : nil;
}

static NSString *address(const struct sockaddr_in *addr) {
    char ip[INET_ADDRSTRLEN];
    if (!inet_ntop(AF_INET, &addr->sin_addr, ip, sizeof ip)) return nil;
    return @(ip);
}

// Request only Internet Gateway Device announcements. Never follow LOCATION URLs.
static void discoverGateways(void (^receive)(NSString *, NSString *)) {
    struct ifaddrs *interfaces;
    if (getifaddrs(&interfaces)) return;
    int fd = socket(AF_INET, SOCK_DGRAM, IPPROTO_UDP);
    if (fd < 0) { freeifaddrs(interfaces); return; }
    struct sockaddr_in group = {.sin_len=sizeof(group), .sin_family=AF_INET, .sin_port=htons(1900)};
    inet_pton(AF_INET, "239.255.255.250", &group.sin_addr);
    const char request[] = "M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\n"
        "MAN: \"ssdp:discover\"\r\nMX: 2\r\nST: urn:schemas-upnp-org:device:InternetGatewayDevice:1\r\n\r\n";
    BOOL sent = NO;
    for (struct ifaddrs *it = interfaces; it; it = it->ifa_next) {
        if (!it->ifa_addr || it->ifa_addr->sa_family != AF_INET ||
            !(it->ifa_flags & IFF_UP) || !(it->ifa_flags & IFF_MULTICAST) ||
            (it->ifa_flags & (IFF_LOOPBACK|IFF_POINTOPOINT))) continue;
        struct sockaddr_in *src = (struct sockaddr_in *)it->ifa_addr;
        if (!localIP(address(src))) continue;
        if (setsockopt(fd, IPPROTO_IP, IP_MULTICAST_IF, &src->sin_addr, sizeof(src->sin_addr))) continue;
        if (sendto(fd, request, sizeof(request)-1, 0, (struct sockaddr *)&group, sizeof(group)) > 0) sent = YES;
    }
    freeifaddrs(interfaces);
    struct pollfd p = {.fd=fd, .events=POLLIN};
    NSTimeInterval end = NSProcessInfo.processInfo.systemUptime + 3;
    while (sent && NSProcessInfo.processInfo.systemUptime < end) {
        int n = poll(&p, 1, 250);
        if (!n) continue;
        if (n < 0 || !(p.revents & POLLIN)) break;
        @autoreleasepool {
            char buffer[8192];
            struct sockaddr_in sender;
            socklen_t len = sizeof(sender);
            ssize_t count = recvfrom(fd, buffer, sizeof(buffer), MSG_DONTWAIT, (struct sockaddr *)&sender, &len);
            if (count < 1) continue;
            NSString *ip = address(&sender);
            NSString *label = gatewayReply([[NSString alloc] initWithBytes:buffer length:count encoding:NSISOLatin1StringEncoding]);
            if (label && localIP(ip)) receive(ip,label);
        }
    }
    close(fd);
}

@implementation Discovery {
    NSMutableArray *_browsers, *_services;
    void (^_found)(NSString *, NSString *);
}
- (void)start:(void (^)(NSString *, NSString *))found {
    _found = [found copy];
    _browsers = [NSMutableArray array];
    _services = [NSMutableArray array];
    for (NSString *type in @[@"_http._tcp.", @"_https._tcp.", @"_ssh._tcp."]) {
        NSNetServiceBrowser *browser = [NSNetServiceBrowser new];
        browser.delegate = self;
        [_browsers addObject:browser];
        [browser searchForServicesOfType:type inDomain:@"local."];
    }
    dispatch_async(dispatch_get_global_queue(QOS_CLASS_UTILITY,0), ^{
        discoverGateways(^(NSString *ip, NSString *label) {
            dispatch_async(dispatch_get_main_queue(), ^{
                if (self->_found) self->_found(ip,label);
            });
        });
    });
}
- (void)netServiceBrowser:(NSNetServiceBrowser *)browser didFindService:(NSNetService *)service moreComing:(BOOL)more {
    [_services addObject:service];
    service.delegate = self;
    [service resolveWithTimeout:4];
}
- (void)netServiceDidResolveAddress:(NSNetService *)service {
    NSString *label = routerBrand(service.name) ?: routerBrand(service.hostName);
    if (!label || !_found) return;
    for (NSData *data in service.addresses) {
        const struct sockaddr_in *addr = data.bytes;
        if (data.length < sizeof(*addr) || addr->sin_family != AF_INET) continue;
        NSString *ip = address(addr);
        if (localIP(ip)) _found(ip,label);
    }
}
- (void)stop {
    _found = nil;
    for (NSNetServiceBrowser *browser in _browsers) { browser.delegate = nil; [browser stop]; }
    for (NSNetService *service in _services) { service.delegate = nil; [service stop]; }
    _browsers = _services = nil;
}
@end
