//! 螢幕座標可為負數；候選窗在縮放後也必須留在工作區。
use windows::Win32::Foundation::RECT;

pub fn place(x: i32, y: i32, caret_height: i32, width: i32, height: i32, work: RECT) -> RECT {
    let width = width
        .max(1)
        .min(work.right.saturating_sub(work.left).max(1));
    let height = height
        .max(1)
        .min(work.bottom.saturating_sub(work.top).max(1));
    let left = x.clamp(work.left, work.right.saturating_sub(width).max(work.left));
    let below = y.saturating_add(caret_height).saturating_add(2);
    let above = y.saturating_sub(height).saturating_sub(2);
    // 下方放得下放下方，否則放上方；上下都放不下（特大字級的直排、游標在螢幕中間，#396）時放在空間較大的一邊，
    // 再推回工作區，蓋住游標附近的部分最少：以前一律放上方，游標在上半部時整個被推回來蓋住游標下方。
    let room_below = work.bottom.saturating_sub(below);
    let room_above = y.saturating_sub(2).saturating_sub(work.top);
    let top = if height <= room_below || height > room_above && room_below >= room_above {
        below
    } else {
        above
    }
    .clamp(work.top, work.bottom.saturating_sub(height).max(work.top));
    RECT {
        left,
        top,
        right: left.saturating_add(width),
        bottom: top.saturating_add(height),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn tall_windows_take_the_roomier_side_of_the_caret() {
        let work = RECT { left: 0, top: 0, right: 1920, bottom: 1040 };
        // 放得下：下方；下方放不下而上方放得下：上方（跟以前一樣）。
        assert_eq!(place(100, 300, 20, 300, 200, work).top, 322);
        assert_eq!(place(100, 900, 20, 300, 200, work).top, 698);
        // #396：上下都放不下。游標在上半部（下方空間大）：放下方再推回工作區，蓋住的部分最少。
        let r = place(100, 300, 20, 300, 800, work);
        assert_eq!((r.top, r.bottom), (240, 1040));
        // 游標在下半部（上方空間大）：放上方再推回工作區。
        let r = place(100, 700, 20, 300, 800, work);
        assert_eq!((r.top, r.bottom), (0, 800));
    }
    #[test]
    fn scaled_windows_fit_negative_monitors_and_extreme_carets() {
        for work in [
            RECT {
                left: 0,
                top: 0,
                right: 1920,
                bottom: 1040,
            },
            RECT {
                left: -1920,
                top: -200,
                right: 0,
                bottom: 840,
            },
        ] {
            for (x, y) in [
                (work.left, work.top),
                (work.right - 1, work.bottom - 1),
                (i32::MIN, i32::MIN),
                (i32::MAX, i32::MAX),
            ] {
                for dpi in [96, 120, 144, 192, 288, 384] {
                    let r = place(x, y, 20 * dpi / 96, 400 * dpi / 96, 600 * dpi / 96, work);
                    assert!(
                        r.left >= work.left
                            && r.top >= work.top
                            && r.right <= work.right
                            && r.bottom <= work.bottom
                    );
                    assert!(r.right > r.left && r.bottom > r.top);
                }
            }
        }
    }
}
