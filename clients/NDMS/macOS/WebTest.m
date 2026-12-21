// Local WebKit integration check. All HTML and responses live in memory.
#import "WebInstall.h"
@interface Fixture : WebInstall
@end
@implementation Fixture
- (void)load:(NSString *)phase path:(NSString *)path seconds:(int)seconds {
    [self setValue:phase forKey:@"phase"];
    [self setValue:[NSDate dateWithTimeIntervalSinceNow:20] forKey:@"deadline"];
    NSString *html = [[NSString stringWithContentsOfFile:@"fixture.html" encoding:NSUTF8StringEncoding error:NULL] stringByReplacingOccurrencesOfString:@"VERSION_TAG" withString:[NSBundle.mainBundle objectForInfoDictionaryKey:@"CFBundleShortVersionString"]];
    [self.view loadHTMLString:html baseURL:[NSURL URLWithString:[@"https://router.invalid" stringByAppendingString:path]]];
}
@end
int main(void) {
    @autoreleasepool {
        [NSApplication sharedApplication];
        NSWindow *window = [[NSWindow alloc] initWithContentRect:NSMakeRect(0,0,560,510) styleMask:NSWindowStyleMaskTitled backing:NSBackingStoreBuffered defer:NO];
        Fixture *fixture = [Fixture new];
        __block BOOL done = NO;
        fixture.update = ^(NSString *state,NSString *message) {
            NSLog(@"%@ %@",state,message);
            if ([state isEqual:@"error"]) exit(1);
            done = [state isEqual:@"done"];
        };
        [fixture start:RouterOrigin(@"router.invalid")];
        [window.contentView addSubview:fixture.view]; fixture.view.hidden=YES;
        NSDate *deadline = [NSDate dateWithTimeIntervalSinceNow:28];
        while (!done && deadline.timeIntervalSinceNow>0)
            [NSRunLoop.currentRunLoop runUntilDate:[NSDate dateWithTimeIntervalSinceNow:0.1]];
        [fixture stop];
        if (!done) return 1;
        puts("WebKit workflow passed");
    }
}
