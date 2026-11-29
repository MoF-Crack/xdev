import { mount, flushPromises } from '@vue/test-utils';
import { describe, it, expect, vi } from 'vitest';
const ui=vi.hoisted(()=>({message:{success:vi.fn(),error:vi.fn(),warning:vi.fn(),info:vi.fn()},dialog:{warning:vi.fn(),info:vi.fn()}}));
vi.mock('naive-ui',async original=>({...await original(),useMessage:()=>ui.message,useDialog:()=>ui.dialog}));
import AppContent from '../src/AppContent.vue';
import RemoteDevelopmentPage from '../src/pages/RemoteDevelopmentPage.vue';
import { installWailsMocks, cleanupWailsMocks } from './mocks/wails.js';

describe('Serial remote command argv contract',()=>{
 const cases=[
  ['simple_control','go version',['go','version']],
  ['whitespace_control','go   env\tGOPATH',['go','env','GOPATH']],
  ['quoted_single_token','go env "GOPATH"',['go','env','GOPATH']],
  ['quoted_space_argument','go build "a b.go"',['go','build','a b.go']],
 ];
 for(const [name,input,expected] of cases) it(name,async()=>{
  const exec=vi.fn(async()=> 'fixture-only');
  installWailsMocks({GetBootstrapState:async()=>({initialized:true,categories:[],stats:{},favorites:[]}),GetAvailableUpdates:async()=>[],GetIgnoredTools:async()=>[],GetSniffConfig:async()=>({}),SniffServiceStatus:async()=>({}),GetMigrationMode:async()=> 'junction',ScanLegacyDir:async()=>[],GetFavorites:async()=>[],GetDashboardStats:async()=>({}),GetCategories:async()=>[],GetToolsByCategory:async()=>[],ExecRemoteInstance:exec});
  const w=mount(AppContent,{shallow:true,global:{renderStubDefaultSlot:true,stubs:{RemoteDevelopmentPage:false,AsyncState:false,SectionCard:false}}});
  try {
   await flushPromises();w.vm.selectedView='remote';w.vm.remoteInstances=[{id:'owned-fixture',adapter:'docker',status:'running',addresses:[]}];w.vm.remoteLoading=false;await flushPromises();
   const page=w.findComponent(RemoteDevelopmentPage);expect(page.exists()).toBe(true);
   await page.get('input[data-field="remote-command"]').setValue(input);
   const button=page.get('button[data-action="exec-remote"]');expect(button.element.disabled).toBe(false);await button.trigger('click');await flushPromises();
   expect(exec).toHaveBeenCalledOnce();const args=exec.mock.calls[0][2];console.log('SERIAL_REMOTE='+JSON.stringify({case:name,input,actual:args,expected}));expect(args).toEqual(expected);
  } finally {w.unmount();cleanupWailsMocks();}
 });
});
