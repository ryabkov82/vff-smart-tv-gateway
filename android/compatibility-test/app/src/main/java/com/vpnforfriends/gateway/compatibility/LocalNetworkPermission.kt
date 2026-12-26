package com.vpnforfriends.gateway.compatibility

import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import android.os.Build

object LocalNetworkPermission {
    const val NAME = "android.permission.ACCESS_LOCAL_NETWORK"

    fun required(sdkInt: Int = Build.VERSION.SDK_INT): Boolean = sdkInt >= 37

    fun granted(context: Context): Boolean {
        if (!required()) return true
        return context.checkSelfPermission(permissionName()) == PackageManager.PERMISSION_GRANTED
    }

    fun permissionName(): String {
        return if (Build.VERSION.SDK_INT >= 37) {
            Manifest.permission.ACCESS_LOCAL_NETWORK
        } else {
            NAME
        }
    }
}
