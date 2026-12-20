#import <UIKit/UIKit.h>

// Both callbacks must update an already visible window without user input.
int main(void) {
    UIWindow *window = [[UIWindow alloc] initWithFrame:CGRectMake(0, 0, 390, 844)];
    UILabel *timer = [[UILabel alloc] initWithFrame:CGRectMake(0, 80, 300, 40)];
    UILabel *queue = [[UILabel alloc] initWithFrame:CGRectMake(0, 140, 300, 40)];
    timer.text = @"Timer waiting";
    queue.text = @"Queue waiting";
    [window addSubview:timer];
    [window addSubview:queue];
    [window makeKeyAndVisible];
    [NSTimer scheduledTimerWithTimeInterval:0.5 repeats:NO block:^(NSTimer *sender) {
        timer.text = @"Timer fired";
    }];
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 750 * NSEC_PER_MSEC), dispatch_get_main_queue(), ^{
        queue.text = @"Queue fired";
    });
    return 0;
}
