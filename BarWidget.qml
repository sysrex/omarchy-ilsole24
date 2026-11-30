import QtQuick
import Quickshell
import qs.Ui as Ui

Ui.BarWidget {
  id: root
  moduleName: "io.github.sysrex.sole-reader"

  implicitWidth: button.implicitWidth
  implicitHeight: button.implicitHeight

  Ui.BarIconButton {
    id: button
    anchors.fill: root
    bar: root.bar
    text: "\uf1ea"
    tooltipText: "Open Sole Reader"
    pressFeedbackButtons: Qt.LeftButton
    Accessible.role: Accessible.Button
    Accessible.name: tooltipText
    Accessible.onPressAction: button.triggerPress(Qt.LeftButton)

    onPressed: function(mouseButton) {
      if (mouseButton !== Qt.LeftButton) return

      Quickshell.execDetached(["sh", "-c", `
        export PATH="\${PATH:+$PATH:}$HOME/.local/bin"
        if command -v sole-reader >/dev/null; then
          exec sole-reader pick
        fi
        exec omarchy-notification-send "Sole Reader is missing" "Install sole-reader on your session PATH or in ~/.local/bin."
      `])
    }
  }
}
