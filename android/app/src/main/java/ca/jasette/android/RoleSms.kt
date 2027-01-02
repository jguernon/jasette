package ca.jasette.android

import android.app.role.RoleManager
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import android.provider.Telephony

object RoleSms {
    fun actif(ctx: Context): Boolean = runCatching {
        if (Build.VERSION.SDK_INT >= 29) ctx.getSystemService(RoleManager::class.java)?.isRoleHeld(RoleManager.ROLE_SMS) == true
        else Telephony.Sms.getDefaultSmsPackage(ctx) == ctx.packageName
    }.getOrDefault(false)

    @Suppress("DEPRECATION")
    fun demande(ctx: Context): Intent? = runCatching {
        if (!ctx.packageManager.hasSystemFeature(PackageManager.FEATURE_TELEPHONY)) return null
        if (Build.VERSION.SDK_INT >= 29) {
            val roles = ctx.getSystemService(RoleManager::class.java) ?: return null
            if (!roles.isRoleAvailable(RoleManager.ROLE_SMS)) return null
            roles.createRequestRoleIntent(RoleManager.ROLE_SMS)
        } else Intent(Telephony.Sms.Intents.ACTION_CHANGE_DEFAULT)
            .putExtra(Telephony.Sms.Intents.EXTRA_PACKAGE_NAME, ctx.packageName)
    }.getOrNull()
}
