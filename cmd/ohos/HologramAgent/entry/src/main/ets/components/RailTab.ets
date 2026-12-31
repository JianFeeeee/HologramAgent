/**
 * 底部导航单项：矢量图标 + 文字。
 * active 必须 @Prop 才能在父组件 currentTab 变化时刷新高亮。
 */

import { ANIM_NORMAL } from '../common/Constants';
import { MotionBase } from './MotionBase';

export interface TabItem {
  icon: Resource;
  label: string;
  pageId: string;
}

@Component
export struct RailTab {
  icon: Resource = $r('app.media.ic_tab_chat');
  @Prop label: string = '';
  @Prop active: boolean = false;
  @Prop accent: string = '';
  @Prop muted: string = '';

  build() {
    // 底部导航按压反馈：交给 MotionBase 统一（flexWeight 由外层调用点的
    // .layoutWeight(1) 负责，这里内部只需撑满自己那一格）。
    MotionBase({ pressEnabled: true }) {
      Column({ space: 3 }) {
        Image(this.icon)
          .width(22)
          .height(22)
          .fillColor(this.active ? this.accent : this.muted)
          // 选中态的颜色迁移必须写在子节点上：父容器的 .animation()
          // 只驱动它自己的属性，不会下传给 Image / Text。
          .animation({ duration: ANIM_NORMAL, curve: Curve.EaseOut })
          .draggable(false)

        Text(this.label)
          .fontSize(10)
          // fontWeight 不可插值，切换时仍是跳变，只对颜色做过渡
          .fontWeight(this.active ? FontWeight.Medium : FontWeight.Normal)
          .fontColor(this.active ? this.accent : this.muted)
          .animation({ duration: ANIM_NORMAL, curve: Curve.EaseOut })
          .maxLines(1)
      }
      .justifyContent(FlexAlign.Center)
      .alignItems(HorizontalAlign.Center)
      .width('100%')
      .height(48)
    }
  }
}
