import QtQuick
import Quickshell
import qs.Commons
import qs.Ui

// modelfuse's icon in Omarchy's bar, put there by modelfuse (Settings → Bar icon).
// A click drops down its panel under the bar, where the click was; a right
// click opens its window. modelfuse is started if it isn't running.
BarWidget {
  id: root
  moduleName: "usemodelfuse.modelfuse"

  // written in by modelfuse when it puts the widget here
  readonly property string modelfuse: "__MODELFUSE__"

  implicitWidth: button.implicitWidth
  implicitHeight: button.implicitHeight

  BarIconButton {
    id: button
    anchors.fill: parent
    bar: root.bar
    text: String.fromCodePoint(0xf15c6) // nf-md-bird
    tooltipText: "modelfuse"
    onPressed: function(b) {
      Quickshell.execDetached(b === Qt.RightButton ? [root.modelfuse, "app"] : [root.modelfuse, "panel"])
    }
  }
}
