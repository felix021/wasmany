#import <UIKit/UIKit.h>

static NSInteger created, reused, requests, fittings;
static UILabel *status;

@interface FittingTile : UICollectionViewCell
@property(nonatomic, strong) UILabel *caption;
@property(nonatomic) NSInteger index;
@end

@implementation FittingTile
- (instancetype)initWithFrame:(CGRect)frame {
    self = [super initWithFrame:frame];
    if (self) {
        created++;
        _caption = [[UILabel alloc] init];
        _caption.font = [UIFont systemFontOfSize:16];
        _caption.numberOfLines = 0;
        _caption.translatesAutoresizingMaskIntoConstraints = NO;
        [self.contentView addSubview:_caption];
        [NSLayoutConstraint activateConstraints:@[
            [_caption.leadingAnchor constraintEqualToAnchor:self.contentView.leadingAnchor constant:8],
            [_caption.trailingAnchor constraintEqualToAnchor:self.contentView.trailingAnchor constant:-8],
            [_caption.topAnchor constraintEqualToAnchor:self.contentView.topAnchor constant:8],
            [_caption.bottomAnchor constraintEqualToAnchor:self.contentView.bottomAnchor constant:-8],
        ]];
    }
    return self;
}
- (void)prepareForReuse {
    [super prepareForReuse];
    reused++;
}
- (UICollectionViewLayoutAttributes *)preferredLayoutAttributesFittingAttributes:
    (UICollectionViewLayoutAttributes *)attributes {
    fittings++;
    if ((self.index & 1) == 0) {
        return [super preferredLayoutAttributesFittingAttributes:attributes];
    }
    UICollectionViewLayoutAttributes *copy = [attributes copy];
    CGSize size = copy.size;
    if (self.index % 4 == 1) {
        size.height = 44;
    } else {
        CGSize target = CGSizeMake(size.width, UILayoutFittingCompressedSize.height);
        CGSize fitted = [self.contentView systemLayoutSizeFittingSize:target
            withHorizontalFittingPriority:UILayoutPriorityRequired
            verticalFittingPriority:UILayoutPriorityFittingSizeLevel];
        size.height = fitted.height + 20;
    }
    copy.size = size;
    return copy;
}
@end

@interface FittingGrid : NSObject <UICollectionViewDataSource, UICollectionViewDelegate>
@property(nonatomic, strong) UICollectionView *grid;
@property(nonatomic) BOOL expanded;
@end

@implementation FittingGrid
- (NSInteger)numberOfSectionsInCollectionView:(UICollectionView *)grid {
    return 3;
}
- (NSInteger)collectionView:(UICollectionView *)grid numberOfItemsInSection:(NSInteger)section {
    return section == 1 ? 0 : 5000;
}
- (UICollectionViewCell *)collectionView:(UICollectionView *)grid
                  cellForItemAtIndexPath:(NSIndexPath *)index {
    requests++;
    FittingTile *tile = [grid dequeueReusableCellWithReuseIdentifier:@"tile" forIndexPath:index];
    tile.index = index.item;
    NSString *suffix = (index.item % 4 == 2) ? @"\nSecond line\nThird line" : @"";
    if (self.expanded && index.section == 0 && index.item == 0) {
        suffix = @"\nSecond line\nThird line\nFourth line";
    }
    tile.caption.text = [NSString stringWithFormat:@"Item %ld / %ld%@",
                         (long)index.section, (long)index.item, suffix];
    return tile;
}
- (void)collectionView:(UICollectionView *)grid didSelectItemAtIndexPath:(NSIndexPath *)index {
    status.text = [NSString stringWithFormat:@"Selected %ld / %ld reused %ld",
                   (long)index.section, (long)index.item, (long)reused];
    if (index.section == 0 && index.item == 0) {
        self.expanded = YES;
        FittingTile *tile = (FittingTile *)[grid cellForItemAtIndexPath:index];
        tile.caption.text = @"Item 0 / 0\nSecond line\nThird line\nFourth line";
    }
    [grid deselectItemAtIndexPath:index animated:NO];
}
- (void)jump:(UIButton *)sender {
    [self.grid scrollToItemAtIndexPath:[NSIndexPath indexPathForItem:0 inSection:2]
                      atScrollPosition:UICollectionViewScrollPositionTop animated:NO];
}
@end

static FittingGrid *source;

int main(void) {
    UIWindow *window = [[UIWindow alloc] initWithFrame:CGRectMake(0, 0, 390, 844)];
    status = [[UILabel alloc] initWithFrame:CGRectMake(16, 20, 275, 44)];
    [window addSubview:status];

    UICollectionViewFlowLayout *layout = [[UICollectionViewFlowLayout alloc] init];
    layout.itemSize = CGSizeMake(170, 50);
    layout.estimatedItemSize = UICollectionViewFlowLayoutAutomaticSize;
    layout.sectionInset = UIEdgeInsetsMake(8, 10, 8, 10);
    layout.minimumLineSpacing = 10;
    layout.minimumInteritemSpacing = 10;

    UICollectionView *grid = [[UICollectionView alloc] initWithFrame:CGRectMake(0, 74, 390, 240)
                                                collectionViewLayout:layout];
    source = [[FittingGrid alloc] init];
    source.grid = grid;
    grid.delegate = source;
    grid.dataSource = source;
    [grid registerClass:FittingTile.class forCellWithReuseIdentifier:@"tile"];
    [window addSubview:grid];

    UIButton *jump = [UIButton buttonWithType:UIButtonTypeSystem];
    jump.frame = CGRectMake(302, 20, 76, 44);
    [jump setTitle:@"Jump" forState:UIControlStateNormal];
    [jump addTarget:source action:@selector(jump:) forControlEvents:UIControlEventTouchUpInside];
    [window addSubview:jump];

    [grid reloadData];
    status.text = [NSString stringWithFormat:@"Created %ld, fitted %ld", (long)created, (long)fittings];
    [window makeKeyAndVisible];
    return 0;
}
