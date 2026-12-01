import QtQuick
import QtQuick.Layouts
import Quickshell
import Quickshell.Io
import qs.Commons
import qs.Commons as Commons
import qs.Ui as Ui

// Newspaper-style front page that drops down under the bar icon: the ten
// newest headlines from `sole-reader json`. Click a story, or use Up/Down and
// Enter, to open it. Esc or a click outside closes the page.
Ui.Panel {
  id: root
  moduleName: "io.github.sysrex.sole-reader"
  ipcTarget: "sole-reader"

  property var items: []
  property string errorText: ""
  property bool loading: false
  property int current: -1

  implicitWidth: button.implicitWidth
  implicitHeight: button.implicitHeight

  readonly property string cliPrefix: `export PATH="\${PATH:+$PATH:}$HOME/.local/bin"; `

  function reload() {
    if (loader.running) return
    loading = true
    loader.running = true
  }

  function openItem(index) {
    if (index < 0 || index >= items.length) return
    Quickshell.execDetached(["sh", "-c", cliPrefix + 'exec sole-reader open "$1"', "sh", items[index].url])
    close()
  }

  function missingCli() {
    Quickshell.execDetached(["sh", "-c", `omarchy-notification-send "Sole Reader is missing" "Install sole-reader on your session PATH or in ~/.local/bin."`])
  }

  onOpenedChanged: if (opened) { current = -1; reload() }

  Process {
    id: loader
    command: ["sh", "-c", root.cliPrefix + "command -v sole-reader >/dev/null || exit 127; exec sole-reader json"]
    stdout: StdioCollector {
      onStreamFinished: {
        try {
          const data = JSON.parse(text)
          root.items = data.items || []
          root.errorText = root.items.length === 0 ? (data.error || "No headlines cached yet.") : ""
        } catch (e) {
          root.errorText = "Could not read headlines."
        }
        root.loading = false
      }
    }
    onExited: function(code) {
      if (code === 127) { root.loading = false; root.errorText = "sole-reader is not installed."; root.missingCli() }
      else if (code !== 0 && root.items.length === 0) { root.loading = false; if (!root.errorText) root.errorText = "Could not load headlines." }
    }
  }

  Ui.BarIconButton {
    id: button
    anchors.fill: root
    bar: root.bar
    text: ""
    tooltipText: "Open Sole Reader"
    pressFeedbackButtons: Qt.LeftButton
    Accessible.role: Accessible.Button
    Accessible.name: tooltipText
    Accessible.onPressAction: button.triggerPress(Qt.LeftButton)

    onPressed: function(mouseButton) {
      if (mouseButton === Qt.LeftButton) root.toggle()
    }
  }

  Ui.KeyboardPanel {
    id: panel
    anchorItem: button
    owner: root
    bar: root.bar
    open: root.opened
    focusTarget: keys
    padding: 0
    contentWidth: panel.fittedContentWidth(Style.space(520))
    // Fixed size: the card must not shrink to a box while headlines load.
    contentHeight: panel.fittedContentHeight(Style.space(700), Style.space(700))

    Ui.PanelKeyCatcher {
      id: keys
      anchors.fill: parent
      onMoveRequested: function(dx, dy) {
        if (root.items.length === 0 || dy === 0) return
        root.current = root.current < 0
          ? (dy > 0 ? 0 : root.items.length - 1)
          : Math.max(0, Math.min(root.items.length - 1, root.current + dy))
      }
      onActivateRequested: root.openItem(root.current)
      onCloseRequested: root.close()
      onTextKey: function(t) { if (t.toLowerCase() === "r") root.reload() }

      NewsPage {
        anchors.fill: parent
        radius: Style.cornerRadius
        items: root.items
        errorText: root.errorText
        loading: root.loading
        current: root.current
        u: Style.space(1)
        onActivated: function(index) { root.openItem(index) }
      }
    }
  }
}
