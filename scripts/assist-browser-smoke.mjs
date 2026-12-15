import {createRequire} from 'node:module'
import assert from 'node:assert/strict'

const require=createRequire(import.meta.url)
const {chromium}=require(process.env.PLAYWRIGHT_MODULE??'playwright')
const origin=process.env.ONRUNE_TEST_ORIGIN??'http://127.0.0.1:8080'
const token=process.env.ONRUNE_TEST_TOKEN
assert.ok(token,'Use a disposable token for the data-platform demo')
const browser=await chromium.launch({executablePath:process.env.CHROMIUM_PATH,headless:true})
try{
 const page=await browser.newPage({viewport:{width:390,height:844}})
 page.setDefaultTimeout(6500)
 await page.goto(origin)
 await page.getByLabel('Session access token').fill(token)
 await page.getByRole('button',{name:'Connect',exact:true}).click()
 await page.getByLabel('Goal',{exact:true}).selectOption('activate')
 await page.getByRole('button',{name:'Start',exact:true}).click()
 await page.getByLabel('Workspace name',{exact:true}).fill('Synthetic workspace')
 assert.equal(await page.getByText('Optional: describe the answer in your own words',{exact:true}).count(),0)
 await page.getByRole('button',{name:'Send',exact:true}).click()
 await page.getByRole('button',{name:'Continue',exact:true}).click()
 await page.getByText('Optional: describe the answer in your own words',{exact:true}).click()
 await page.getByLabel('Describe the current answer',{exact:true}).fill('We stream events')
 await page.getByRole('button',{name:'Ask model for a suggestion'}).click()
 await page.getByRole('status').filter({hasText:'Suggested answer: Events'}).waitFor()
 assert.equal(await page.getByRole('button',{name:'Approve',exact:true}).count(),0)
 await page.getByRole('button',{name:'Use this answer',exact:true}).click()
 await page.getByRole('button',{name:'Approve',exact:true}).waitFor()
 assert.equal(await page.getByRole('status').filter({hasText:'Goal complete'}).count(),0)
 await page.getByRole('button',{name:'Approve',exact:true}).click()
 await page.getByLabel('Choose destinations',{exact:true}).selectOption('Web')
 await page.getByRole('button',{name:'Send',exact:true}).click()
 await page.getByRole('button',{name:'Approve',exact:true}).click()
 await page.getByRole('status').filter({hasText:'Goal complete'}).waitFor()
 console.log('Mobile browser verified preview, explicit acceptance, independent approval and goal completion.')
}finally{await browser.close()}
