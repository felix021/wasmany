#import <UIKit/UIKit.h>

@interface Tile : UICollectionViewCell
@property(nonatomic, strong) UILabel *caption;
@end

static NSInteger created, reused;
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

@interface Grid : NSObject <UICollectionViewDataSource, UICollectionViewDelegate>
@end

static UILabel *status;
@implementation Grid
- (NSInteger)numberOfSectionsInCollectionView:(UICollectionView *)grid {
    return 3;
}
- (NSInteger)collectionView:(UICollectionView *)grid numberOfItemsInSection:(NSInteger)section {
    return section == 1 ? 0 : 5000;
}
- (UICollectionViewCell *)collectionView:(UICollectionView *)grid cellForItemAtIndexPath:(NSIndexPath *)index {
    Tile *tile = [grid dequeueReusableCellWithReuseIdentifier:@"tile" forIndexPath:index];
    tile.caption.text = [NSString stringWithFormat:@"Item %ld / %ld", (long)index.section, (long)index.item];
    return tile;
}
- (void)collectionView:(UICollectionView *)grid didSelectItemAtIndexPath:(NSIndexPath *)index {
    status.text = [NSString stringWithFormat:@"Selected %ld / %ld reused %ld", (long)index.section, (long)index.item, (long)reused];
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
    layout.itemSize = CGSizeMake(110, 48);
    layout.sectionInset = UIEdgeInsetsMake(8, 15, 8, 15);
    layout.minimumLineSpacing = 12;
    layout.minimumInteritemSpacing = 10;
    UICollectionView *grid = [[UICollectionView alloc] initWithFrame:CGRectMake(0, 70, 390, 240)
                                                collectionViewLayout:layout];
    source = [[Grid alloc] init];
    grid.delegate = source;
    grid.dataSource = source;
    [grid registerClass:[Tile class] forCellWithReuseIdentifier:@"tile"];
    [window addSubview:grid];
    [grid reloadData];
    status.text = [NSString stringWithFormat:@"Created %ld", (long)created];
    [window makeKeyAndVisible];
    return 0;
}
