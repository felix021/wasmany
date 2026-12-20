// ArkUI calls emitted for a Stage page with a controlled Slider.
class Index extends ViewPU {
  constructor(parent, params, localStorage, elmtId = -1, paramsLambda = undefined, extraInfo) {
    super(parent, localStorage, elmtId, extraInfo);
    this.level = 0.5;
    this.changes = 0;
    this.mode = -1;
    this.finalizeConstruction();
  }

  initialRender() {
    Column.create();
    Slider.create({ value: this.level, min: -1, max: 2, step: 0.25 });
    Slider.accessibilityText('Volume');
    Slider.onChange((value, mode) => {
      this.level = value;
      this.changes = this.changes + 1;
      this.mode = mode;
    });
    Slider.pop();
    Text.create('Level: ' + this.level);
    Text.pop();
    Text.create('Changes: ' + this.changes);
    Text.pop();
    Text.create('Mode: ' + this.mode);
    Text.pop();
    Button.createWithLabel('Restore defaults');
    Button.onClick(() => { this.level = 0.5; });
    Button.pop();
    Slider.create({ min: 5, max: 2, step: 0 });
    Slider.accessibilityText('Locked slider');
    Slider.enabled(false);
    Slider.pop();
    Column.pop();
  }
}

registerNamedRoute(() => new Index(undefined, {}), "pages/Index");
