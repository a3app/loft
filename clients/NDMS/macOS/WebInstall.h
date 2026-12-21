#import <WebKit/WebKit.h>

NSURL *RouterOrigin(NSString *address);

@interface WebInstall : NSObject <WKNavigationDelegate, WKUIDelegate>
@property(nonatomic, readonly) WKWebView *view;
@property(nonatomic, readonly) BOOL installing;
@property(copy) void (^update)(NSString *state, NSString *message);
- (void)start:(NSURL *)origin;
- (void)stop;
- (void)openPanel;
@end
