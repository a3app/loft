// Exercise the read-only checks and Entware bootstrap without network access.
const fs = require('node:fs');
const vm = require('node:vm');
const assert = require('node:assert/strict');

async function scenario({disk='-1', init='', model='NC-1913', arch, release='5.1.10', running=false, login=false, reject=false}={}) {
    const commands=[];
    const context=vm.createContext({
        window:{}, location:{pathname:login?'/login':'/opkg'},
        setTimeout:fn=>setImmediate(fn),
        document:{
            querySelector:sel=>sel.startsWith('select')?{parentElement:{value:disk}}:null,
            querySelectorAll:()=>[{getAttribute:()=>null,parentElement:{innerText:'Сценарий initrc'},value:init}]
        },
        fetch:async (url,options)=>{
            if(url==='/apps/loft/api/status')return {ok:running,json:()=>({version:'loft 1.0.48 (LOFT/1.0)',arch:'mipsel'})};
            if(url==='/rci/show/version')return {ok:true,json:()=>({model,arch,release})};
            assert.equal(url,'/rci/');
            commands.push(JSON.parse(options.body).parse);
            return {ok:true,json:()=>({status:[{status:reject?'error':'message'}]})};
        }
    });
    const run=vm.runInContext('('+fs.readFileSync('web-install.js','utf8')+')',context);
    const poll=async (phase,cpu)=>{
        const tick=()=>run(phase,cpu,'1.0.48');
        tick();
        for(let i=0;i<6;i++)await new Promise(setImmediate);
        return tick();
    };
    let result=await poll('login','');
    if(result.state==='bootstrap')result=await poll('bootstrap',result.arch);
    return {result,commands};
}
(async()=>{
    for(const [args,state] of [
        [{login:true},'wait'], [{running:true},'done'], [{disk:'USB'},'error'],
        [{init:'/opt/custom'},'error'], [{release:'4.9'},'error'], [{model:'Unknown'},'error'],
        [{disk:'storage',init:'/opt/etc/init.d/rc.unslung'},'files'],
        [{model:'Other',arch:'armv7l'},'error']
    ]){
        const {result,commands}=await scenario(args);
        assert.equal(result.state,state);
        assert.deepEqual(commands,[]);
    }
    const first=await scenario();
    assert.equal(first.result.state,'recheck');
    assert.deepEqual(first.commands,['opkg disk storage:/ https://bin.entware.net/mipselsf-k3.4/installer/mipsel-installer.tar.gz']);
    assert.equal((await scenario({reject:true})).result.state,'error');
    assert.match((await scenario({model:'Other',arch:'arm64'})).commands[0],/aarch64-installer/);
    console.log('Web installation checks passed');
})().catch(err=>{console.error(err);process.exitCode=1;});
