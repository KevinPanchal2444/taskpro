/** Tests run in the browser that is installed here, so nothing has to be downloaded: Edge on Windows, Chrome elsewhere. At night the others come too. */
export const browserName = (process.env.TASKPRO_BROWSER || 'chromium') as 'chromium' | 'firefox' | 'webkit'
export const launchOptions = browserName === 'chromium' ? { channel: process.platform === 'win32' ? 'msedge' : 'chrome' } : {}
