#import <UIKit/UIKit.h>

static UILabel *status;
static const uint8_t payload[] = {0x00, 0xff, 0x42, 0x7f, 0x00, 0x81};
static NSString *const notes = @"Notes café ✓";

@interface FileStore : NSObject
@property(nonatomic, strong) NSFileManager *manager;
@property(nonatomic, strong) NSURL *directory;
@end

@implementation FileStore
- (NSURL *)entry:(NSString *)name {
    return [self.directory URLByAppendingPathComponent:name];
}
- (BOOL)validStore {
    NSURL *store = [self entry:@"FileStore"];
    NSURL *note = [store URLByAppendingPathComponent:@"notes.txt"];
    NSURL *bin = [store URLByAppendingPathComponent:@"payload.bin"];
    NSURL *empty = [store URLByAppendingPathComponent:@"Empty"];
    NSString *text = [NSString stringWithContentsOfURL:note encoding:NSUTF8StringEncoding error:NULL];
    NSData *data = [[NSData alloc] initWithContentsOfURL:bin options:0 error:NULL];
    BOOL isDir = NO;
    if (![text isEqualToString:notes] || data.length != sizeof(payload) ||
        ![self.manager fileExistsAtPath:empty.path isDirectory:&isDir] || !isDir ||
        [self.manager fileExistsAtPath:[self entry:@"Staging"].path] ||
        [self.manager fileExistsAtPath:[store URLByAppendingPathComponent:@"old.txt"].path]) {
        return NO;
    }
    uint8_t actual[sizeof(payload)] = {0};
    [data getBytes:actual length:sizeof(actual)];
    return memcmp(actual, payload, sizeof(payload)) == 0 &&
        [self.manager contentsOfDirectoryAtPath:store.path error:NULL].count == 3;
}
- (void)save:(UIButton *)sender {
    if ([self validStore]) {
        status.text = @"Saved notes and data";
        return;
    }
    NSURL *stage = [self entry:@"Staging"];
    NSURL *store = [self entry:@"FileStore"];
    NSURL *empty = [stage URLByAppendingPathComponent:@"Empty"];
    NSURL *old = [stage URLByAppendingPathComponent:@"old.txt"];
    NSURL *note = [stage URLByAppendingPathComponent:@"notes.txt"];
    NSURL *bin = [stage URLByAppendingPathComponent:@"payload.bin"];
    NSError *error = nil;
    NSData *data = [NSData dataWithBytes:payload length:sizeof(payload)];
    BOOL saved = [self.manager createDirectoryAtURL:empty withIntermediateDirectories:YES attributes:nil error:&error] &&
        [@"old contents" writeToFile:old.path atomically:YES encoding:NSUTF8StringEncoding error:&error] &&
        [data writeToURL:bin options:NSDataWritingAtomic error:&error] &&
        [self.manager moveItemAtPath:old.path toPath:note.path error:&error] &&
        [notes writeToURL:note atomically:YES encoding:NSUTF8StringEncoding error:&error] &&
        [self.manager moveItemAtURL:stage toURL:store error:&error] && [self validStore];
    status.text = saved ? @"Saved notes and data" : [NSString stringWithFormat:@"Save failed (%ld)", (long)error.code];
}
- (void)erase:(UIButton *)sender {
    NSError *error = nil;
    BOOL deleted = [self.manager removeItemAtURL:[self entry:@"FileStore"] error:&error];
    status.text = deleted ? @"Deleted files" : [NSString stringWithFormat:@"Delete failed (%ld)", (long)error.code];
}
- (void)load {
    if ([self validStore]) {
        status.text = @"Restored notes and data";
    } else if (![self.manager fileExistsAtPath:[self entry:@"FileStore"].path] &&
               ![self.manager fileExistsAtPath:[self entry:@"Staging"].path]) {
        status.text = @"Fresh store";
    } else {
        status.text = @"Incomplete store";
    }
}
@end

static UIButton *button(NSString *title, id target, SEL action, CGFloat x) {
    UIButton *button = [UIButton buttonWithType:UIButtonTypeSystem];
    button.frame = CGRectMake(x, 80, 150, 48);
    [button setTitle:title forState:UIControlStateNormal];
    [button setTitleColor:UIColor.blueColor forState:UIControlStateNormal];
    [button addTarget:target action:action forControlEvents:UIControlEventTouchUpInside];
    return button;
}

static FileStore *fileStore;

int main(void) {
    UIWindow *window = [[UIWindow alloc] initWithFrame:CGRectMake(0, 0, 390, 844)];
    status = [[UILabel alloc] initWithFrame:CGRectMake(20, 22, 350, 42)];
    [window addSubview:status];
    fileStore = [[FileStore alloc] init];
    fileStore.manager = NSFileManager.defaultManager;
    fileStore.directory = [fileStore.manager URLsForDirectory:NSApplicationSupportDirectory inDomains:NSUserDomainMask].firstObject;
    [window addSubview:button(@"Save files", fileStore, @selector(save:), 20)];
    [window addSubview:button(@"Delete files", fileStore, @selector(erase:), 190)];
    [fileStore load];
    [window makeKeyAndVisible];
    return 0;
}
