import QtQuick
import QtQuick.Layouts

import org.kde.kirigami as Kirigami
import org.kde.plasma.components as PlasmaComponents3
import org.kde.plasma.core as PlasmaCore
import org.kde.plasma.extras as PlasmaExtras
import org.kde.plasma.plasmoid

PlasmaExtras.Representation {
    id: fullRoot

    implicitWidth: Kirigami.Units.gridUnit * 19
    implicitHeight: Kirigami.Units.gridUnit * 16
    collapseMarginsHint: true

    header: PlasmaExtras.PlasmoidHeading {
        visible: !(Plasmoid.containmentDisplayHints & PlasmaCore.Types.ContainmentDrawsPlasmoidHeading)

        contentItem: RowLayout {
            spacing: Kirigami.Units.smallSpacing * 2

            CaffeineIcon {
                Layout.preferredWidth: Kirigami.Units.iconSizes.medium
                Layout.preferredHeight: Kirigami.Units.iconSizes.medium
                Layout.alignment: Qt.AlignVCenter
                state: root.engineState
                offline: root.offline
                warning: root.breakerTripped
            }

            ColumnLayout {
                Layout.fillWidth: true
                Layout.alignment: Qt.AlignVCenter
                spacing: 0

                PlasmaExtras.Heading {
                    Layout.fillWidth: true
                    level: 4
                    text: i18n("AgentKit Caffeine")
                    elide: Text.ElideRight
                }

                PlasmaComponents3.Label {
                    Layout.fillWidth: true
                    text: root.statusSubtitle
                    font.pointSize: Kirigami.Theme.smallFont.pointSize
                    opacity: 0.72
                    elide: Text.ElideRight
                }
            }

            PlasmaComponents3.Switch {
                id: forceAwakeSwitch
                Layout.alignment: Qt.AlignVCenter
                checked: root.overrideActive
                enabled: !root.offline && !root.breakerTripped
                onToggled: root.setOverride(checked, "indefinite")

                PlasmaComponents3.ToolTip.visible: hovered
                PlasmaComponents3.ToolTip.text: i18n("Toggle Force Awake (Indefinite)")
            }
        }
    }

    contentItem: Item {
        implicitWidth: bodyLayout.implicitWidth + Kirigami.Units.largeSpacing * 2
        implicitHeight: bodyLayout.implicitHeight + Kirigami.Units.largeSpacing * 2

        ColumnLayout {
            id: bodyLayout
            anchors {
                fill: parent
                margins: Kirigami.Units.largeSpacing
            }
            spacing: Kirigami.Units.smallSpacing * 2

            Kirigami.InlineMessage {
                Layout.fillWidth: true
                type: Kirigami.MessageType.Warning
                visible: !root.offline && root.breakerTripped
                text: i18n("Caffeine disabled: %1", root.breakerReason)
            }

            Kirigami.InlineMessage {
                Layout.fillWidth: true
                type: Kirigami.MessageType.Information
                visible: root.offline
                text: i18n("Daemon offline. Run 'agentkit caffeine daemon' to connect.")
            }

            // Status Summary Section
            RowLayout {
                Layout.fillWidth: true
                spacing: Kirigami.Units.smallSpacing * 1.5

                Rectangle {
                    id: statusBadge
                    readonly property color badgeAccent: {
                        if (root.offline) {
                            return Kirigami.Theme.disabledTextColor;
                        }
                        if (root.breakerTripped) {
                            return Kirigami.Theme.negativeTextColor;
                        }
                        if (root.isActiveState) {
                            return Kirigami.Theme.positiveTextColor;
                        }
                        return Kirigami.Theme.neutralTextColor;
                    }

                    implicitWidth: badgeLabel.implicitWidth + Kirigami.Units.smallSpacing * 3
                    implicitHeight: badgeLabel.implicitHeight + Kirigami.Units.smallSpacing
                    radius: Kirigami.Units.smallSpacing
                    color: Qt.rgba(badgeAccent.r, badgeAccent.g, badgeAccent.b, 0.16)
                    border.width: 1
                    border.color: Qt.rgba(badgeAccent.r, badgeAccent.g, badgeAccent.b, 0.45)

                    PlasmaComponents3.Label {
                        id: badgeLabel
                        anchors.centerIn: parent
                        text: root.offline ? i18n("Offline") : (root.isActiveState ? i18n("Active") : i18n("Inactive"))
                        font.bold: true
                        font.pointSize: Kirigami.Theme.smallFont.pointSize
                        color: statusBadge.badgeAccent
                    }
                }

                PlasmaComponents3.Label {
                    Layout.fillWidth: true
                    text: {
                        if (root.offline) {
                            return i18n("Waiting for daemon");
                        }
                        if (root.breakerTripped) {
                            return i18n("Safety lock released");
                        }
                        if (root.enableSource !== "") {
                            return root.enableSource;
                        }
                        return i18n("Normal sleep policy");
                    }
                    opacity: root.isActiveState ? 0.92 : 0.72
                    elide: Text.ElideRight
                }
            }

            // Force Awake Presets
            ColumnLayout {
                Layout.fillWidth: true
                spacing: Kirigami.Units.smallSpacing

                PlasmaComponents3.Label {
                    text: i18n("Force Awake")
                    font.pointSize: Kirigami.Theme.smallFont.pointSize
                    font.bold: true
                    opacity: 0.75
                }

                RowLayout {
                    Layout.fillWidth: true
                    spacing: Kirigami.Units.smallSpacing

                    Repeater {
                        model: [
                            { label: "30m", duration: "30m" },
                            { label: "1h", duration: "1h" },
                            { label: "2h", duration: "2h" },
                            { label: i18n("Indefinite"), duration: "indefinite" }
                        ]

                        delegate: PlasmaComponents3.Button {
                            required property var modelData
                            Layout.fillWidth: true
                            text: modelData.label
                            enabled: !root.offline && !root.breakerTripped
                            onClicked: root.setOverride(true, modelData.duration)
                        }
                    }
                }
            }

            Item {
                Layout.fillHeight: true
            }

            // Release Lock Button
            PlasmaComponents3.Button {
                Layout.fillWidth: true
                icon.name: "system-suspend"
                text: i18n("Release Lock")
                enabled: !root.offline && !root.breakerTripped && root.canRelease
                onClicked: root.releaseLock()
            }
        }
    }
}
