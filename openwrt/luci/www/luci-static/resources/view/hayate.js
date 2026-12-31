'use strict';
'require view';
'require rpc';
'require uci';
'require form';
'require poll';
'require ui';
'require request';

var statusCall = rpc.declare({object:'hayate',method:'status'});
var runCall = rpc.declare({object:'hayate',method:'run',params:['node','mode']});
var stopCall = rpc.declare({object:'hayate',method:'stop'});
var checkUpdate=rpc.declare({object:'hayate',method:'check'});
var updateStatus=rpc.declare({object:'hayate',method:'update_status'});
var installUpdate=rpc.declare({object:'hayate',method:'install',params:['sha']});

return view.extend({
 load:function(){
  return Promise.all([uci.load('hayate'),statusCall(),request.get(L.resource('hayate/nodes.json')).then(function(r){return r.json();})]);
 },
 render:function(data){
  var m=new form.Map('hayate','Hayate 网络测速','填入内网控制中心地址，启用后保存并应用。每日编排在控制中心管理。');
  var s=m.section(form.NamedSection,'main','hayate','控制中心');
  var enabled=s.option(form.Flag,'enabled','启用服务');
  enabled.rmempty=false;
  var host=s.option(form.Value,'host','服务器 IP');
  host.datatype='ipaddr';host.rmempty=false;
  var port=s.option(form.Value,'port','服务器端口');
  port.datatype='port';port.rmempty=false;
  var wan=s.option(form.Value,'wan','出口设备','填写 Linux 设备名，例如 pppoe-wan。留空使用默认路由。');
  wan.datatype='maxlength(15)';wan.placeholder='自动';
  var seconds=s.option(form.Value,'seconds','单方向测试时长（秒）');
  seconds.datatype='range(1,25)';seconds.rmempty=false;
  var cap=s.option(form.Value,'mib','单方向流量上限（MiB）');
  cap.datatype='range(2,4096)';cap.rmempty=false;
  var source=s.option(form.Value,'releasehub','更新源','仅支持 HTTPS，修改后请保存并应用。');
  source.placeholder='https://unraid.111808.xyz:8098';
  var check=E('button',{type:'button',class:'btn'},['检查更新']);
  var install=E('button',{type:'button',class:'btn cbi-button-positive'},['校验并安装']);
  var progress=E('p'),notes=E('div',{style:'white-space:pre-wrap;overflow-wrap:anywhere'}),sha='';
  function showUpdate(v){
   var u=v.update;
   sha=u&&u.update_available?u.artifact.sha256:'';
   install.disabled=!sha||!!v.busy;
   install.style.display=sha?'':'none';
   check.disabled=!!v.busy;
   progress.textContent=(v.message||'')+(u?' · '+u.version+' r'+u.revision+(u.mandatory?' · 必需更新':'')+(u.reason==='content_changed'?' · 同版本内容有变化':''):'');
   notes.textContent=u?u.notes:'';
   if(v.busy)window.setTimeout(readUpdate,1800);
  }
  function readUpdate(){updateStatus().then(showUpdate).catch(function(){progress.textContent='服务正在重启，请刷新页面。';check.disabled=false;});}
  check.onclick=function(){check.disabled=true;return checkUpdate().then(showUpdate).catch(readUpdate);};
  install.onclick=function(){if(sha&&window.confirm('安装会短暂中断测速服务，确认继续？')){install.disabled=true;return installUpdate(sha).then(showUpdate).catch(readUpdate);}};
  install.style.display='none';
  readUpdate();
  var status=E('p'),last=E('p'),msg=E('p');
  var nodes=data[2],labels={},node=E('select',{class:'cbi-input-select','aria-label':'测速节点',style:'max-width:100%'});
  var query=E('input',{class:'cbi-input-text',placeholder:'筛选地区、运营商或 IP'});
  function fill(){
   var q=query.value.trim(),old=node.value;node.replaceChildren();
   nodes.forEach(function(n){
    var id=n.host_ip+':'+n.port;
    labels[id]=n.name;
    if([n.province,n.city,n.carrier,n.name,id].join(' ').indexOf(q)<0)return;
    node.appendChild(E('option',{value:id},[n.name+' · '+id]));
   });
   if(Array.from(node.options).some(function(o){return o.value===old;}))node.value=old;
  }
  query.addEventListener('input',fill);fill();
  var mode=E('select',{class:'cbi-input-select','aria-label':'测试模式'},[
   E('option',{value:'latency'},['TCP 时延']),E('option',{value:'full'},['完整测速']),
   E('option',{value:'download'},['仅下载']),E('option',{value:'upload'},['仅上传'])
  ]);
  var start=E('button',{class:'btn cbi-button-positive',type:'button'},['立即单测']);
  var stop=E('button',{class:'btn cbi-button-negative',type:'button'},['停止']);
  function update(v){
   var task=v.running||v.waiting, t=v.last;
   status.textContent=v.error||((v.online?'控制中心已连接':'控制中心离线 · 可本地单测')+'　待补报 '+v.pending+' 条　'+(task?(v.running?'测速中':'等待调度')+' · '+(labels[task.node]||task.node):'空闲'));
   msg.textContent=v.problem||(!v.bandwidth?'仅 TCP 时延可用。上下行测速需本地会话提供器。':'带宽测试将消耗流量。');
   Array.from(mode.options).forEach(function(o){o.disabled=o.value!=='latency'&&!v.bandwidth;});
   if(!v.bandwidth)mode.value='latency';
   start.disabled=!v.ok||!!task;stop.disabled=!task;
   last.textContent=t?['最近单测或计划任务',labels[t.node]||t.node,new Date(t.finished*1000).toLocaleString(),t.rtt!=null?Number(t.rtt).toFixed(2)+' ms':'',t.down?'↓ '+t.down.toFixed(2)+' Mbps':'',t.up?'↑ '+t.up.toFixed(2)+' Mbps':'',t.error||''].filter(Boolean).join(' · '):'暂无本地记录';
  }
  function show(v){if(v.error)ui.addNotification(null,E('p',{},[v.error]));return statusCall().then(update);}
  start.onclick=function(){if(!node.value)return;start.disabled=true;return runCall(node.value,mode.value).then(show);};
  stop.onclick=function(){return stopCall().then(show);};
  update(data[1]);
  poll.add(function(){return statusCall().then(update);},3);
  return m.render().then(function(el){return E('div',{},[el,E('div',{class:'cbi-section'},[
   E('h3',{},['单次排障']),status,msg,E('div',{style:'display:flex;flex-wrap:wrap;gap:8px;align-items:center'},[query,node,mode,start,stop]),last
  ]),E('details',{class:'cbi-section'},[E('summary',{style:'cursor:pointer'},['关于 Hayate · 软件更新']),progress,notes,E('p',{},[check,' ',install])])]);});
 }
});
