import QtQuick

// The newspaper front page itself. It has no shell dependencies so it can be
// rendered on its own: fill it with `items`, set `u` to the UI scale.
Rectangle {
  id: page

  property var items: []
  property string errorText: ""
  property bool loading: false
  property int current: -1
  property real u: 1
  signal activated(int index)

  readonly property color paper: "#f4efe4"
  readonly property color ink: "#1c1a17"
  readonly property color rule: "#8a8274"
  readonly property color accent: "#9b2c2c"
  readonly property string serif: "Noto Serif"
  readonly property real gutter: Math.round(22 * u)

  function s(n) { return Math.round(n * u) }

  color: paper
  clip: true

  onCurrentChanged: if (current >= 0) list.positionViewAtIndex(current, ListView.Contain)

  ListView {
    id: list
    anchors.fill: parent
    model: page.items
    clip: true
    boundsBehavior: Flickable.StopAtBounds
    interactive: contentHeight > height

    header: Column {
      width: list.width
      topPadding: page.s(20)
      bottomPadding: page.s(6)
      spacing: page.s(6)

      Text {
        anchors.horizontalCenter: parent.horizontalCenter
        text: "Il Sole 24 Ore"
        color: page.ink
        font.family: page.serif
        font.pixelSize: page.s(38)
        font.weight: Font.Black
      }
      Item {
        x: page.gutter
        width: parent.width - 2 * page.gutter
        height: page.s(8)
        Rectangle { width: parent.width; height: Math.max(3, page.s(3)); color: page.ink }
        Rectangle { y: page.s(6); width: parent.width; height: 1; color: page.ink }
      }
      Item {
        x: page.gutter
        width: parent.width - 2 * page.gutter
        height: dateText.implicitHeight + page.s(4)
        Text {
          id: dateText
          text: Qt.formatDate(new Date(), "dddd d MMMM yyyy")
          color: page.ink
          font.family: page.serif
          font.pixelSize: page.s(12)
          font.italic: true
        }
        Text {
          anchors.right: parent.right
          text: page.loading ? "Updating…" : "Top " + page.items.length
          color: page.accent
          font.family: page.serif
          font.pixelSize: page.s(11)
          font.capitalization: Font.AllUppercase
          font.letterSpacing: 1.2
        }
      }
      Rectangle { x: page.gutter; width: parent.width - 2 * page.gutter; height: 1; color: page.ink }
      Text {
        visible: page.items.length === 0
        x: page.gutter
        width: parent.width - 2 * page.gutter
        topPadding: page.s(30)
        bottomPadding: page.s(30)
        text: page.errorText || "Loading headlines…"
        color: page.rule
        font.family: page.serif
        font.pixelSize: page.s(15)
        horizontalAlignment: Text.AlignHCenter
        wrapMode: Text.WordWrap
      }
    }

    delegate: Item {
      id: row
      required property var modelData
      required property int index
      readonly property bool lead: index === 0
      readonly property bool active: page.current === index || mouse.containsMouse
      readonly property real textWidth: width - 2 * page.gutter - page.s(40)

      width: list.width
      height: body.height + page.s(26)

      Rectangle { anchors.fill: parent; color: "#000"; opacity: row.active ? 0.07 : 0 }
      Rectangle {
        visible: row.index > 0
        x: page.gutter; width: parent.width - 2 * page.gutter; height: 1
        color: page.rule; opacity: 0.5
      }

      Text {
        x: page.gutter
        y: page.s(13)
        text: row.index + 1
        color: page.accent
        font.family: page.serif
        font.pixelSize: page.s(row.lead ? 34 : 24)
        font.weight: Font.Black
      }

      Column {
        id: body
        x: page.gutter + page.s(40)
        y: page.s(13)
        width: row.textWidth
        spacing: page.s(4)

        Text {
          width: parent.width
          text: row.modelData.feed + (row.modelData.published ? "  ·  " + row.modelData.published : "")
          color: page.accent
          font.family: page.serif
          font.pixelSize: page.s(10)
          font.capitalization: Font.AllUppercase
          font.letterSpacing: 1
          elide: Text.ElideRight
        }
        Text {
          width: parent.width
          text: row.modelData.title
          color: page.ink
          font.family: page.serif
          font.pixelSize: page.s(row.lead ? 23 : 16)
          font.weight: Font.Bold
          wrapMode: Text.WordWrap
          lineHeight: 1.08
        }
        Text {
          visible: row.modelData.summary !== ""
          width: parent.width
          text: row.modelData.summary
          color: "#4a463f"
          font.family: page.serif
          font.pixelSize: page.s(12)
          wrapMode: Text.WordWrap
          maximumLineCount: row.lead ? 4 : 2
          elide: Text.ElideRight
        }
      }

      MouseArea {
        id: mouse
        anchors.fill: parent
        hoverEnabled: true
        cursorShape: Qt.PointingHandCursor
        onClicked: page.activated(row.index)
      }
    }

    footer: Text {
      width: list.width
      topPadding: page.s(12)
      bottomPadding: page.s(14)
      text: "↑↓ select  ·  Enter read  ·  R refresh  ·  Esc close"
      color: page.rule
      font.family: page.serif
      font.pixelSize: page.s(10)
      horizontalAlignment: Text.AlignHCenter
    }
  }
}
