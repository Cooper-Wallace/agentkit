import QtQuick
import QtQuick.Controls as QQC2

import org.kde.kcmutils as KCM
import org.kde.kirigami as Kirigami

KCM.SimpleKCM {
    id: configGeneral

    property alias cfg_daemonHost: hostField.text
    property alias cfg_daemonPort: portSpinBox.value

    Kirigami.FormLayout {
        QQC2.TextField {
            id: hostField
            Kirigami.FormData.label: i18n("Daemon host:")
            placeholderText: "127.0.0.1"
        }

        QQC2.SpinBox {
            id: portSpinBox
            Kirigami.FormData.label: i18n("Daemon port:")
            from: 1
            to: 65535
            editable: true
        }
    }
}
