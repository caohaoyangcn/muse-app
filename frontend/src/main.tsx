import React from 'react'
import {createRoot} from 'react-dom/client'
import './style.css'
import { applyZoom, readZoom } from './utils/zoom'
import { applyGridZoom, readGridZoom } from './utils/gridZoom'
import { configureClient } from './services/client'
import { wailsClient } from './services/client.wails'
import App from './App'
import ErrorBoundary from './ui/error-boundary'
import { AppTheme } from './ui/theme'

// Bind the Wails-backed transport before anything renders. Views read through
// services/client.ts, so they never touch the generated bindings directly.
configureClient(wailsClient)

// Apply the saved UI and grid scales before the first paint so remembered
// zoom levels do not flash at 100%.
applyZoom(readZoom())
applyGridZoom(readGridZoom())

const container = document.getElementById('root')

const root = createRoot(container!)

root.render(
    <React.StrictMode>
        <AppTheme>
            <ErrorBoundary scope="Muse Video" variant="page">
                <App/>
            </ErrorBoundary>
        </AppTheme>
    </React.StrictMode>
)
