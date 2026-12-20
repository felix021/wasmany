#import <UIKit/UIKit.h>

@interface Rows : NSObject <UITableViewDataSource, UITableViewDelegate>
@end

static UILabel *status;
static NSInteger requests;
@implementation Rows
#ifdef VARIABLE_HEIGHT
- (CGFloat)tableView:(UITableView *)table heightForRowAtIndexPath:(NSIndexPath *)index {
    return (index.row & 1) ? 64 : 32;
}
#endif
- (NSInteger)numberOfSectionsInTableView:(UITableView *)table {
    return 2;
}
- (NSInteger)tableView:(UITableView *)table numberOfRowsInSection:(NSInteger)section {
    return 5000;
}
- (UITableViewCell *)tableView:(UITableView *)table cellForRowAtIndexPath:(NSIndexPath *)index {
    UITableViewCell *cell = [table dequeueReusableCellWithIdentifier:@"row" forIndexPath:index];
    requests++;
#ifdef SELF_SIZING
    UIView *content = cell.contentView;
    UILabel *label = (UILabel *)content.subviews.firstObject;
    if (!label) {
        label = [[UILabel alloc] init];
        label.translatesAutoresizingMaskIntoConstraints = NO;
        label.numberOfLines = 0;
        label.font = [UIFont systemFontOfSize:16];
        [content addSubview:label];
        [NSLayoutConstraint activateConstraints:@[
            [label.topAnchor constraintEqualToAnchor:content.topAnchor constant:8],
            [label.bottomAnchor constraintEqualToAnchor:content.bottomAnchor constant:-8],
            [label.leadingAnchor constraintEqualToAnchor:content.leadingAnchor constant:12],
            [label.trailingAnchor constraintEqualToAnchor:content.trailingAnchor constant:-12]
        ]];
    }
    label.text = [NSString stringWithFormat:@"Section %ld row %ld%@", (long)index.section, (long)index.row,
                       (index.row & 1) ? @"\nSecond line\nThird line" : @""];
#else
    cell.textLabel.text = [NSString stringWithFormat:@"Section %ld row %ld", (long)index.section, (long)index.row];
#endif
    return cell;
}
- (void)tableView:(UITableView *)table didSelectRowAtIndexPath:(NSIndexPath *)index {
    status.text = [NSString stringWithFormat:@"Selected %ld / %ld", (long)index.section, (long)index.row];
    [table deselectRowAtIndexPath:index animated:NO];
}
@end

static Rows *source;
int main(void) {
    UIWindow *window = [[UIWindow alloc] initWithFrame:CGRectMake(0, 0, 390, 844)];
    status = [[UILabel alloc] initWithFrame:CGRectMake(16, 20, 350, 44)];
    [window addSubview:status];
    UITableView *table = [[UITableView alloc] initWithFrame:CGRectMake(0, 70, 390, 240)
                                                     style:UITableViewStylePlain];
    source = [[Rows alloc] init];
    table.delegate = source;
    table.dataSource = source;
#ifdef SELF_SIZING
    table.estimatedRowHeight = 50;
    table.rowHeight = UITableViewAutomaticDimension;
#elif defined(VARIABLE_HEIGHT)
    table.estimatedRowHeight = 44;
#else
    table.rowHeight = 48;
#endif
    [table registerClass:[UITableViewCell class] forCellReuseIdentifier:@"row"];
    [window addSubview:table];
    [table reloadData];
    status.text = [NSString stringWithFormat:@"Requested %ld", (long)requests];
    [window makeKeyAndVisible];
    return 0;
}
