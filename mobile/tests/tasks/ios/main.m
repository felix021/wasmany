#import <UIKit/UIKit.h>

static NSString *taskKey(NSInteger index) {
    return [NSString stringWithFormat:@"Task.%ld", (long)index];
}

static NSString *taskName(NSInteger index) {
    NSString *saved = [NSUserDefaults.standardUserDefaults stringForKey:taskKey(index)];
    return saved ?: [NSString stringWithFormat:@"Task %ld", (long)index];
}

static UIButton *button(NSString *title, id target, SEL action) {
    UIButton *view = [UIButton buttonWithType:UIButtonTypeSystem];
    [view setTitle:title forState:UIControlStateNormal];
    [view setTitleColor:UIColor.blueColor forState:UIControlStateNormal];
    [view addTarget:target action:action forControlEvents:UIControlEventTouchUpInside];
    view.translatesAutoresizingMaskIntoConstraints = NO;
    return view;
}

@interface Editor : UIViewController <UITextFieldDelegate>
@property(nonatomic) NSInteger index;
@property(nonatomic, strong) UITextField *nameField;
@property(nonatomic, strong) UILabel *editState;
@end

@implementation Editor
- (void)viewDidLoad {
    [super viewDidLoad];
    self.title = @"Edit Task";
    self.view.backgroundColor = UIColor.whiteColor;

    UIView *panel = [[UIView alloc] init];
    panel.translatesAutoresizingMaskIntoConstraints = NO;
    [self.view addSubview:panel];

    self.nameField = [[UITextField alloc] init];
    self.nameField.translatesAutoresizingMaskIntoConstraints = NO;
    self.nameField.borderStyle = UITextBorderStyleRoundedRect;
    self.nameField.placeholder = @"Task name";
    self.nameField.text = taskName(self.index);
    self.nameField.delegate = self;
    self.nameField.returnKeyType = UIReturnKeyDone;
    [self.nameField addTarget:self action:@selector(nameChanged:) forControlEvents:UIControlEventEditingChanged];
    [panel addSubview:self.nameField];

    self.editState = [[UILabel alloc] init];
    self.editState.translatesAutoresizingMaskIntoConstraints = NO;
    self.editState.text = @"No changes";
    [panel addSubview:self.editState];

    UIButton *save = button(@"Save", self, @selector(save:));
    [panel addSubview:save];

    UILayoutGuide *safe = self.view.safeAreaLayoutGuide;
    [NSLayoutConstraint activateConstraints:@[
        [panel.leadingAnchor constraintEqualToAnchor:safe.leadingAnchor constant:16],
        [panel.trailingAnchor constraintEqualToAnchor:safe.trailingAnchor constant:-16],
        [panel.topAnchor constraintEqualToAnchor:safe.topAnchor constant:12],
        [panel.heightAnchor constraintEqualToConstant:168],

        [self.nameField.leadingAnchor constraintEqualToAnchor:panel.leadingAnchor constant:8],
        [self.nameField.trailingAnchor constraintEqualToAnchor:panel.trailingAnchor constant:-8],
        [self.nameField.topAnchor constraintEqualToAnchor:panel.topAnchor constant:8],
        [self.nameField.heightAnchor constraintEqualToConstant:42],

        [self.editState.leadingAnchor constraintEqualToAnchor:self.nameField.leadingAnchor],
        [self.editState.trailingAnchor constraintEqualToAnchor:self.nameField.trailingAnchor],
        [self.editState.topAnchor constraintEqualToAnchor:self.nameField.bottomAnchor constant:8],
        [self.editState.heightAnchor constraintEqualToConstant:28],

        [save.leadingAnchor constraintEqualToAnchor:self.nameField.leadingAnchor],
        [save.topAnchor constraintEqualToAnchor:self.editState.bottomAnchor constant:8],
        [save.widthAnchor constraintEqualToConstant:88],
        [save.heightAnchor constraintEqualToConstant:42],
    ]];
}
- (void)nameChanged:(UITextField *)sender {
    self.editState.text = @"Changed";
}
- (BOOL)textField:(UITextField *)sender shouldChangeCharactersInRange:(NSRange)range
replacementString:(NSString *)replacement {
    return NSMaxRange(range) <= sender.text.length && replacement != nil;
}
- (BOOL)textFieldShouldReturn:(UITextField *)sender {
    [sender resignFirstResponder];
    return YES;
}
- (void)save:(UIButton *)sender {
    [NSUserDefaults.standardUserDefaults setObject:self.nameField.text forKey:taskKey(self.index)];
    [self.view endEditing:YES];
    [self.navigationController popViewControllerAnimated:NO];
}
@end

@interface Tasks : UIViewController <UITableViewDataSource, UITableViewDelegate>
@property(nonatomic, strong) UITableView *table;
@end

@implementation Tasks
- (void)viewDidLoad {
    [super viewDidLoad];
    self.title = @"Tasks";
    self.view.backgroundColor = UIColor.whiteColor;

    UIButton *jump = button(@"Jump", self, @selector(jump:));
    [self.view addSubview:jump];

    self.table = [[UITableView alloc] initWithFrame:CGRectMake(0, 0, 0, 0) style:UITableViewStylePlain];
    self.table.translatesAutoresizingMaskIntoConstraints = NO;
    self.table.rowHeight = 44;
    self.table.delegate = self;
    self.table.dataSource = self;
    [self.table registerClass:UITableViewCell.class forCellReuseIdentifier:@"task"];
    [self.view addSubview:self.table];

    UILayoutGuide *safe = self.view.safeAreaLayoutGuide;
    [NSLayoutConstraint activateConstraints:@[
        [jump.leadingAnchor constraintEqualToAnchor:safe.leadingAnchor constant:16],
        [jump.topAnchor constraintEqualToAnchor:safe.topAnchor],
        [jump.widthAnchor constraintEqualToConstant:88],
        [jump.heightAnchor constraintEqualToConstant:42],
        [self.table.leadingAnchor constraintEqualToAnchor:safe.leadingAnchor],
        [self.table.trailingAnchor constraintEqualToAnchor:safe.trailingAnchor],
        [self.table.topAnchor constraintEqualToAnchor:jump.bottomAnchor],
        [self.table.bottomAnchor constraintEqualToAnchor:safe.bottomAnchor],
    ]];
}
- (void)viewWillAppear:(BOOL)animated {
    [super viewWillAppear:animated];
    [self.table reloadData];
}
- (void)jump:(UIButton *)sender {
    [self.table scrollToRowAtIndexPath:[NSIndexPath indexPathForRow:500 inSection:0]
                         atScrollPosition:UITableViewScrollPositionTop animated:NO];
}
- (NSInteger)tableView:(UITableView *)table numberOfRowsInSection:(NSInteger)section {
    return 1000;
}
- (UITableViewCell *)tableView:(UITableView *)table cellForRowAtIndexPath:(NSIndexPath *)path {
    UITableViewCell *cell = [table dequeueReusableCellWithIdentifier:@"task" forIndexPath:path];
    cell.textLabel.text = taskName(path.row);
    return cell;
}
- (void)tableView:(UITableView *)table didSelectRowAtIndexPath:(NSIndexPath *)path {
    [table deselectRowAtIndexPath:path animated:NO];
    Editor *editor = [[Editor alloc] init];
    editor.index = path.row;
    [self.navigationController pushViewController:editor animated:NO];
}
@end

@interface AppDelegate : UIResponder <UIApplicationDelegate>
@property(nonatomic, strong) UIWindow *window;
@property(nonatomic) NSInteger phase;
@end

@implementation AppDelegate
- (BOOL)application:(UIApplication *)app didFinishLaunchingWithOptions:(NSDictionary *)options {
    UIWindow *window = [[UIWindow alloc] initWithFrame:CGRectMake(0, 0, 390, 844)];
    UINavigationController *nav = [[UINavigationController alloc]
        initWithRootViewController:[[Tasks alloc] init]];
    nav.navigationBarHidden = YES;
    window.rootViewController = nav;
    self.window = window;
    [window makeKeyAndVisible];
    return YES;
}
- (void)applicationWillResignActive:(UIApplication *)app {
    self.phase = 1;
}
- (void)applicationDidEnterBackground:(UIApplication *)app {
    if (self.phase == 1 && app.applicationState == UIApplicationStateBackground) self.phase = 2;
}
- (void)applicationWillEnterForeground:(UIApplication *)app {
    if (self.phase == 2) self.phase = 3;
}
- (void)applicationDidBecomeActive:(UIApplication *)app {
    if (self.phase == 3 && app.applicationState == UIApplicationStateActive) {
        UINavigationController *nav = (UINavigationController *)self.window.rootViewController;
        if ([nav.topViewController isKindOfClass:Editor.class]) {
            ((Editor *)nav.topViewController).editState.text = @"Resumed";
        }
    }
    self.phase = 0;
}
@end

int main(int argc, char **argv) {
    return UIApplicationMain(argc, argv, nil, @"AppDelegate");
}
