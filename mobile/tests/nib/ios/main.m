#import <UIKit/UIKit.h>

static NSInteger tableDecoded, gridDecoded, tableReused, gridReused, errors;
static UILabel *status;

@interface SDCTextFieldCell : UITableViewCell
@property(nonatomic, weak) IBOutlet UIView *borderView;
@property(nonatomic, weak) IBOutlet UIView *textFieldContainer;
@property(nonatomic, strong) UILabel *caption;
@end

@implementation SDCTextFieldCell
- (instancetype)initWithCoder:(NSCoder *)coder {
    self = [super initWithCoder:coder];
    if (self) {
        tableDecoded++;
        if (![coder allowsKeyedCoding] || ![coder containsValueForKey:@"UIContentView"] ||
            self.contentView != [coder decodeObjectForKey:@"UIContentView"]) errors++;
    }
    return self;
}
- (void)awakeFromNib {
    [super awakeFromNib];
    if (!self.borderView || !self.textFieldContainer || self.borderView.superview != self.contentView ||
        self.textFieldContainer.superview != self.borderView || self.caption) errors++;
    self.caption = [[UILabel alloc] initWithFrame:CGRectMake(16, 2, 224, 22)];
    [self.textFieldContainer addSubview:self.caption];
}
- (void)prepareForReuse {
    [super prepareForReuse];
    if (!self.caption || !self.textFieldContainer) errors++;
    tableReused++;
}
@end

@interface SDCActionCell : UICollectionViewCell
@property(nonatomic, weak) IBOutlet UIView *highlightedBackgroundView;
@property(nonatomic, weak) IBOutlet UIStackView *stackView;
@property(nonatomic, weak) IBOutlet UILabel *titleLabel;
@end

@implementation SDCActionCell
- (instancetype)initWithCoder:(NSCoder *)coder {
    self = [super initWithCoder:coder];
    if (self) {
        gridDecoded++;
        if (![[coder decodeObjectForKey:@"UIReuseIdentifier"] isEqual:@"actionCell"]) errors++;
    }
    return self;
}
- (void)awakeFromNib {
    [super awakeFromNib];
    if (!self.highlightedBackgroundView || !self.stackView || ![self.titleLabel.text isEqualToString:@"Label"] ||
        ![self.stackView.arrangedSubviews containsObject:self.titleLabel]) errors++;
}
- (void)prepareForReuse {
    [super prepareForReuse];
    if (!self.titleLabel) errors++;
    gridReused++;
}
@end

@interface NibSource : NSObject <UITableViewDataSource, UITableViewDelegate, UICollectionViewDataSource, UICollectionViewDelegate>
@property(nonatomic, strong) UITableView *table;
@property(nonatomic, strong) UICollectionView *grid;
@end

@implementation NibSource
- (NSInteger)tableView:(UITableView *)view numberOfRowsInSection:(NSInteger)section { return 10000; }
- (NSInteger)collectionView:(UICollectionView *)view numberOfItemsInSection:(NSInteger)section { return 10000; }
- (UITableViewCell *)tableView:(UITableView *)view cellForRowAtIndexPath:(NSIndexPath *)index {
    SDCTextFieldCell *cell = [view dequeueReusableCellWithIdentifier:@"table" forIndexPath:index];
    cell.caption.text = [NSString stringWithFormat:@"Nib row %ld", (long)index.row];
    return cell;
}
- (UICollectionViewCell *)collectionView:(UICollectionView *)view cellForItemAtIndexPath:(NSIndexPath *)index {
    SDCActionCell *cell = [view dequeueReusableCellWithReuseIdentifier:@"actionCell" forIndexPath:index];
    cell.titleLabel.text = [NSString stringWithFormat:@"Nib item %ld", (long)index.item];
    return cell;
}
- (void)tableView:(UITableView *)view didSelectRowAtIndexPath:(NSIndexPath *)index {
    status.text = [NSString stringWithFormat:@"Selected row %ld", (long)index.row];
}
- (void)collectionView:(UICollectionView *)view didSelectItemAtIndexPath:(NSIndexPath *)index {
    status.text = [NSString stringWithFormat:@"Selected item %ld", (long)index.item];
}
- (void)jump:(id)sender {
    [self.table scrollToRowAtIndexPath:[NSIndexPath indexPathForRow:8000 inSection:0]
                   atScrollPosition:UITableViewScrollPositionTop animated:NO];
    [self.grid scrollToItemAtIndexPath:[NSIndexPath indexPathForItem:6000 inSection:0]
                    atScrollPosition:UICollectionViewScrollPositionTop animated:NO];
    status.text = !errors && tableDecoded > 0 && gridDecoded > 0 && tableReused > 0 && gridReused > 0 ?
        @"Jumped with nib reuse" : @"Nib lifecycle error";
}
- (NSInteger)tableDecodes { return tableDecoded; }
- (NSInteger)gridDecodes { return gridDecoded; }
- (NSInteger)lifecycleErrors { return errors; }
@end

static NibSource *source;

int main(void) {
    UIWindow *window = [[UIWindow alloc] initWithFrame:CGRectMake(0, 0, 390, 844)];
    source = [[NibSource alloc] init];
    source.table = [[UITableView alloc] initWithFrame:CGRectMake(0, 84, 390, 168) style:UITableViewStylePlain];
    source.table.rowHeight = 42;
    source.table.dataSource = source;
    source.table.delegate = source;
    [source.table registerNib:[UINib nibWithNibName:@"TextFieldCell" bundle:nil] forCellReuseIdentifier:@"table"];

    UICollectionViewFlowLayout *layout = [[UICollectionViewFlowLayout alloc] init];
    layout.itemSize = CGSizeMake(178, 42);
    layout.minimumLineSpacing = 8;
    source.grid = [[UICollectionView alloc] initWithFrame:CGRectMake(8, 274, 374, 140) collectionViewLayout:layout];
    source.grid.dataSource = source;
    source.grid.delegate = source;
    [source.grid registerNib:[UINib nibWithNibName:@"ActionCell" bundle:NSBundle.mainBundle]
          forCellWithReuseIdentifier:@"actionCell"];
    status = [[UILabel alloc] initWithFrame:CGRectMake(20, 20, 238, 44)];
    status.text = @"Nib ready";
    UIButton *jump = [UIButton buttonWithType:UIButtonTypeSystem];
    jump.frame = CGRectMake(263, 20, 104, 44);
    [jump setTitle:@"Jump" forState:UIControlStateNormal];
    [jump setTitleColor:UIColor.blueColor forState:UIControlStateNormal];
    [jump addTarget:source action:@selector(jump:) forControlEvents:UIControlEventTouchUpInside];
    [window addSubview:status];
    [window addSubview:jump];
    [window addSubview:source.table];
    [window addSubview:source.grid];
    [window makeKeyAndVisible];
    return 0;
}
