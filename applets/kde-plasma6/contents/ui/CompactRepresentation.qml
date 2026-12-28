import QtQuick
import QtQuick.Layouts

import org.kde.kirigami as Kirigami

Item {
    id: compactRoot

    Layout.minimumWidth: Kirigami.Units.iconSizes.small
    Layout.minimumHeight: Kirigami.Units.iconSizes.small
    Layout.preferredWidth: Kirigami.Units.iconSizes.medium
    Layout.preferredHeight: Kirigami.Units.iconSizes.medium

    implicitWidth: Kirigami.Units.iconSizes.medium
    implicitHeight: Kirigami.Units.iconSizes.medium

    Accessible.role: Accessible.Button
    Accessible.name: root.tooltipMain
    Accessible.description: root.tooltipSub

    CaffeineIcon {
        id: panelIcon
        anchors.centerIn: parent
        width: Math.min(parent.width, parent.height)
        height: width
        state: root.engineState
        offline: root.offline
        warning: root.breakerTripped
    }

    MouseArea {
        anchors.fill: parent
        acceptedButtons: Qt.LeftButton
        onClicked: root.expanded = !root.expanded
    }
}
