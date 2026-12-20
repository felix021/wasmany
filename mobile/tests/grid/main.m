#import <UIKit/UIKit.h>

static NSInteger created, reused, sized;
static UILabel *status;

@interface Tile : UICollectionViewCell
@property(nonatomic, strong) UILabel *caption;
@end

@implementation Tile
- (instancetype)initWithFrame:(CGRect)frame {
    self = [super initWithFrame:frame];
    if (self) {
        created++;
        _caption = [[UILabel alloc] initWithFrame:self.contentView.bounds];
        [self.contentView addSubview:_caption];
    }
    return self;
}
- (void)prepareForReuse {
    [super prepareForReuse];
    reused++;
}
@end

@interface Grid : NSObject <UICollectionViewDataSource, UICollectionViewDelegateFlowLayout>
@end

@implementation Grid
- (NSInteger)numberOfSectionsInCollectionView:(UICollectionView *)grid {
    return 3;
}
- (NSInteger)collectionView:(UICollectionView *)grid numberOfItemsInSection:(NSInteger)section {
    return section == 1 ? 0 : 5000;
}
- (CGSize)collectionView:(UICollectionView *)grid layout:(UICollectionViewLayout *)layout
      sizeForItemAtIndexPath:(NSIndexPath *)index {
    if (layout != grid.collectionViewLayout || index.section == 1) {
        return CGSizeMake(0, 0);
    }
    sized++;
    switch (index.item % 3) {
        case 0: return CGSizeMake(68, 29.5);
        case 1: return CGSizeMake(118, 60.5);
        default: return CGSizeMake(149.5, 42);
    }
}
- (UICollectionViewCell *)collectionView:(UICollectionView *)grid
                  cellForItemAtIndexPath:(NSIndexPath *)index {
    Tile *tile = [grid dequeueReusableCellWithReuseIdentifier:@"tile" forIndexPath:index];
    tile.caption.frame = tile.contentView.bounds;
    tile.caption.text = [NSString stringWithFormat:@"Item %ld / %ld",
                         (long)index.section, (long)index.item];
    return tile;
}
- (void)collectionView:(UICollectionView *)grid didSelectItemAtIndexPath:(NSIndexPath *)index {
    status.text = [NSString stringWithFormat:@"Selected %ld / %ld reused %ld",
                   (long)index.section, (long)index.item, (long)reused];
    [grid deselectItemAtIndexPath:index animated:NO];
    if (index.item == 4999 && index.section == 2) {
        UICollectionViewFlowLayout *layout = (UICollectionViewFlowLayout *)grid.collectionViewLayout;
        layout.scrollDirection = UICollectionViewScrollDirectionHorizontal;
        [grid scrollToItemAtIndexPath:[NSIndexPath indexPathForItem:0 inSection:0]
                     atScrollPosition:UICollectionViewScrollPositionLeft animated:NO];
    }
}
@end

static Grid *source;

int main(void) {
    UIWindow *window = [[UIWindow alloc] initWithFrame:CGRectMake(0, 0, 390, 844)];
    status = [[UILabel alloc] initWithFrame:CGRectMake(16, 20, 350, 44)];
    [window addSubview:status];

    UICollectionViewFlowLayout *layout = [[UICollectionViewFlowLayout alloc] init];
    layout.sectionInset = UIEdgeInsetsMake(8, 10, 12, 14);
    layout.minimumLineSpacing = 12;
    layout.minimumInteritemSpacing = 10;
    UICollectionView *grid = [[UICollectionView alloc] initWithFrame:CGRectMake(0, 70, 220, 140)
                                                collectionViewLayout:layout];
    source = [[Grid alloc] init];
    grid.delegate = source;
    grid.dataSource = source;
    [grid registerClass:[Tile class] forCellWithReuseIdentifier:@"tile"];
    [window addSubview:grid];
    [grid reloadData];
    status.text = [NSString stringWithFormat:@"Created %ld, sized %ld", (long)created, (long)sized];
    [window makeKeyAndVisible];
    return 0;
}
