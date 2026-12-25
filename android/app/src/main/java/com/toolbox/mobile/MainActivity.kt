package com.toolbox.mobile

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.runtime.Composable
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.rememberNavController
import com.toolbox.mobile.ui.home.HomeScreen
import com.toolbox.mobile.ui.imagegen.ImagegenScreen
import com.toolbox.mobile.ui.theme.ToolboxTheme
import com.toolbox.mobile.ui.transfer.TransferScreen

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        setContent {
            ToolboxTheme {
                AppNav()
            }
        }
    }
}

@Composable
private fun AppNav() {
    val nav = rememberNavController()
    NavHost(navController = nav, startDestination = "home") {
        composable("home") { HomeScreen(onOpen = { route -> nav.navigate(route) }) }
        composable("transfer") { TransferScreen(onBack = { nav.popBackStack() }) }
        composable("imagegen") { ImagegenScreen(onBack = { nav.popBackStack() }) }
    }
}
