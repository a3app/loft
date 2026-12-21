#import <Foundation/Foundation.h>

BOOL localIP(NSString *value);
NSString *routerBrand(NSString *text);
NSString *gatewayReply(NSString *response);

@interface Discovery : NSObject <NSNetServiceBrowserDelegate, NSNetServiceDelegate>
- (void)start:(void (^)(NSString *ip, NSString *label))found;
- (void)stop;
@end
