const O={sql:"查库",redis:"查缓存",kafka:"查 Kafka"},L={sql:"SQL 查询",redis:"Redis 命令",kafka:"Kafka 消息"},A=["lua","js","go","exec"],j={lua:"Lua（内置，开销最低）",js:"JavaScript（goja）",go:"Go（yaegi，禁止阻塞原语）",exec:"exec 外部进程（Python 等）"},I={enabled:!1,engine:"lua",timeout:"50ms",request:"",response:"",command:"",env:""},M=["http","grpc","websocket","kafka","redis"],B=["GET","POST","PUT","DELETE","PATCH"],K={protocol:"http",method:"GET",url:"https://api.example.com",path:"",concurrency:2,requests:10,duration:0,timeout:30,rampUp:0,body:"",grpcService:"",grpcMethod:"",grpcReflection:!0,grpcProtoFile:"",grpcTLS:!1,grpcInsecure:!1,grpcCodec:"json",grpcStreamMessages:1,grpcStreamInterval:0,kafkaBrokers:"127.0.0.1:9092",kafkaTopic:"",kafkaKey:"",kafkaCodec:"raw",kafkaProtoFile:"",kafkaMessageType:"",kafkaCompression:"none",kafkaAcks:"all",kafkaHotKeyRatio:0,kafkaHotKeys:"",kafkaAllowedTopics:"",redisAddr:"127.0.0.1:6379",redisUsername:"",redisPassword:"",redisDB:0,redisPoolSize:200,redisCommand:"",redisArgs:"",chaosEnabled:!1,chaosLatency:0,chaosJitter:0,chaosErrorRate:0,chaosDropRate:0,chaosMessage:""},N=`protocol: http
url: https://api.example.com
method: GET
concurrency: 2
requests: 10
duration: 60s
timeout: 30s
headers:
  Content-Type: application/json

# 变量与函数：{{.token}} 引用变量，{{randomInt 1 100}} 调用函数
# variables:
#   tenant: demo

# 数据源连接：前后置处理器按名字引用，密码支持 \${ENV}
# connections:
#   cache:
#     type: redis
#     addr: 127.0.0.1:6379
#     password: "\${REDIS_PASSWORD}"

# 前置处理器：查库/查缓存/查 Kafka，结果写进变量表
# pre_processors:
#   - type: sql
#     connection: main_db
#     query: "SELECT id FROM users WHERE id = {{randomInt 1 100}} LIMIT 1"
#     output_variables: [id]

# 后置处理器：把响应写回缓存
# post_processors:
#   - type: redis
#     connection: cache
#     command: SETEX
#     args: ["user:{{.id}}", "60", "{{.response_body}}"]

# 脚本钩子：请求前按真实请求体算值，响应后改写变量，引擎可选 lua / js / go / exec
# script:
#   engine: lua
#   timeout: 50ms
#   request: |
#     req.headers["X-Sign"] = hmacSHA256(vars.app_secret, req.body)
#   response: |
#     vars.code = tostring(resp.status)
`,F={indent:2,lineWidth:120,noRefs:!0};function u(e){return e.split(/[,，\n]/).map(n=>n.trim()).filter(Boolean)}let C=0;function g(e){return C+=1,`${e}-${C}`}function U(e,n){const t={sql:"main_db",redis:"main_cache",kafka:"main_mq"}[e];let r=t,l=2;for(;n.some(m=>m.name===r);)r=`${t}_${l}`,l+=1;return{id:g("conn"),name:r,kind:e,driver:"mysql",dsn:"",addr:"127.0.0.1:6379",password:"",db:"0",brokers:"127.0.0.1:9092"}}function H(e){return{id:g("conn"),name:e.name,kind:e.type,driver:e.driver||"mysql",dsn:e.dsn||"",addr:e.addr||"",password:e.password||"",db:String(e.db??0),brokers:(e.brokers??[]).join(",")}}function G(e,n){const s=n.find(t=>t.kind===e)?.name??"";return{id:g("proc"),kind:e,name:"",connection:s,query:e==="sql"?"SELECT 1 AS one":"",command:e==="redis"?"GET":"",args:"",output:"",outputVariables:"",timeout:3,onError:"continue",enabled:!0,mode:"produce",topic:"",key:"",value:"",readCount:1}}function w(e){const n={};for(const s of e){const t=s.name.trim();if(t){if(s.kind==="sql"){const r={type:"sql",dsn:s.dsn.trim()};s.driver.trim()&&s.driver!=="auto"&&(r.driver=s.driver.trim()),n[t]=r;continue}if(s.kind==="redis"){const r={type:"redis",addr:s.addr.trim()};s.password.trim()&&(r.password=s.password.trim()),s.db.trim()&&(r.db=Number(s.db)),n[t]=r;continue}n[t]={type:"kafka",brokers:u(s.brokers)}}}return n}function $(e){return e.map(n=>{const s={type:n.kind,connection:n.connection.trim(),enabled:n.enabled,on_error:n.onError,timeout:`${n.timeout}s`};if(n.name.trim()&&(s.name=n.name.trim()),n.output.trim()&&(s.output=n.output.trim()),n.kind==="sql"){s.query=n.query.trim();const t=u(n.outputVariables);return t.length>0&&(s.output_variables=t),s}if(n.kind==="redis"){s.command=n.command.trim();const t=n.args.split(`
`).map(r=>r.trim()).filter(Boolean);return t.length>0&&(s.args=t),s}return s.mode=n.mode,s.topic=n.topic.trim(),n.mode==="produce"?(n.key.trim()&&(s.key=n.key.trim()),s.value=n.value):s.read_count=n.readCount,s})}function W(e,n){const s=new Set(e.map(t=>t.name.trim()).filter(Boolean));for(const t of n){const r=`${O[t.kind]}处理器${t.name.trim()?`「${t.name.trim()}」`:""}`;if(!t.connection.trim())return`${r}未选择连接`;if(!s.has(t.connection.trim()))return`${r}引用的连接「${t.connection.trim()}」不存在`;if(t.kind==="sql"){if(!t.query.trim())return`${r}缺少 SQL 语句`;if(!t.output.trim()&&u(t.outputVariables).length===0)return`${r}需要填写输出变量或结果变量`}if(t.kind==="redis"&&!t.command.trim())return`${r}缺少 Redis 命令`;if(t.kind==="kafka"){if(!t.topic.trim())return`${r}缺少 Topic`;if(t.mode==="produce"&&!t.value.trim())return`${r}缺少消息体`;if(t.mode==="consume"&&!t.output.trim())return`${r}缺少结果变量`}}for(const t of e){const r=t.name.trim();if(r){if(t.kind==="sql"&&!t.dsn.trim())return`连接「${r}」缺少 DSN`;if(t.kind==="redis"&&!t.addr.trim())return`连接「${r}」缺少地址`;if(t.kind==="kafka"&&u(t.brokers).length===0)return`连接「${r}」缺少 Broker`}}return null}function J(e,n,s,t,r,l,m,q){const h=e.protocol==="grpc",P=e.protocol==="kafka",y=e.protocol==="redis",R=e.protocol==="websocket",a={protocol:e.protocol,concurrency:e.concurrency,timeout:`${e.timeout}s`};e.duration>0?a.duration=`${e.duration}s`:a.requests=e.requests;const d={};for(const i of n)i.key.trim()&&(d[i.key.trim()]=i.value.trim());if(h){a.url=e.url.trim().replace(/^(https?|grpc):\/\//i,"").split(/[/?#]/)[0];const i={use_reflection:e.grpcReflection,service:e.grpcService.trim(),method:e.grpcMethod.trim()};e.grpcProtoFile.trim()&&(i.proto_file=e.grpcProtoFile.trim()),Object.keys(d).length>0&&(i.metadata=d),e.grpcTLS&&(i.tls={enabled:!0,insecure_skip_verify:e.grpcInsecure}),e.grpcCodec==="binary"&&(i.codec="binary");const c={};e.grpcStreamMessages>0&&(c.messages=e.grpcStreamMessages),e.grpcStreamInterval>0&&(c.interval=`${e.grpcStreamInterval}ms`),Object.keys(c).length>0&&(i.stream=c),a.grpc=i}else if(P){const i=e.kafkaTopic.trim();i&&(a.topic=i);const c=e.kafkaKey.trim();c&&(a.key=c),Object.keys(d).length>0&&(a.headers=d);const o={brokers:u(e.kafkaBrokers)};e.kafkaCodec==="protobuf"&&(o.codec="protobuf",e.kafkaProtoFile.trim()&&(o.proto_file=e.kafkaProtoFile.trim()),e.kafkaMessageType.trim()&&(o.message_type=e.kafkaMessageType.trim())),e.kafkaCompression!=="none"&&(o.compression=e.kafkaCompression),e.kafkaAcks!=="all"&&(o.acks=e.kafkaAcks,o.idempotent=!1),e.kafkaHotKeyRatio>0&&(o.hot_key_ratio=e.kafkaHotKeyRatio);const p=u(e.kafkaHotKeys);p.length>0&&(o.hot_keys=p);const v=u(e.kafkaAllowedTopics);v.length>0&&(o.allowed_topics=v),a.kafka=o}else if(y){const i=e.redisCommand.trim();i&&(a.command=i);const c=e.redisArgs.split(`
`).map(p=>p.trim()).filter(Boolean);c.length>0&&(a.args=c);const o={addr:e.redisAddr.trim()};e.redisUsername.trim()&&(o.username=e.redisUsername.trim()),e.redisPassword.trim()&&(o.password=e.redisPassword.trim()),e.redisDB>0&&(o.db=e.redisDB),e.redisPoolSize>0&&(o.pool_size=e.redisPoolSize),a.redis=o}else if(R)a.url=e.url.trim(),Object.keys(d).length>0&&(a.headers=d);else{a.method=e.method,a.url=e.url;const i=e.path.trim();i&&(a.url=String(e.url).replace(/\/+$/,"")+(i.startsWith("/")?i:`/${i}`)),Object.keys(d).length>0&&(a.headers=d)}if(e.rampUp>0&&(a.advanced={ramp_up:`${e.rampUp}s`}),e.chaosEnabled){const i={enabled:!0};e.chaosLatency>0&&(i.latency=`${e.chaosLatency}ms`),e.chaosJitter>0&&(i.jitter=`${e.chaosJitter}ms`),e.chaosErrorRate>0&&(i.error_rate=e.chaosErrorRate/100),e.chaosDropRate>0&&(i.drop_rate=e.chaosDropRate/100),e.chaosMessage.trim()&&(i.error_message=e.chaosMessage.trim()),a.chaos=i}const b=e.body.trim();b&&!y&&(a.body=b);const k=s.filter(i=>!(h&&i.type==="STATUS_CODE")).map(i=>{const c={type:i.type};return i.expect.trim()&&(c.expect=i.type==="STATUS_CODE"?Number(i.expect):i.expect.trim()),i.type==="JSONPATH"&&i.jsonpath.trim()&&(c.jsonpath=i.jsonpath.trim()),c}),f=t.filter(i=>i.name.trim()).map(i=>{const c={name:i.name.trim(),type:i.type},o=i.value.trim();return o&&(i.type==="jsonpath"&&(c.jsonpath=o),i.type==="regex"&&(c.regex=o),i.type==="header"&&(c.header=o)),c});if(k.length>0||f.length>0){const i={name:"main"};k.length>0&&(i.verify=k),f.length>0&&(i.extractors=f),a.apis=[i]}const S=w(r);Object.keys(S).length>0&&(a.connections=S);const _=$(l);_.length>0&&(a.pre_processors=_);const E=$(m);E.length>0&&(a.post_processors=E);const T=x(q);return T&&(a.script=T),a}function x(e){if(!e.enabled)return null;const n={engine:e.engine},s=e.timeout.trim();if(s&&(n.timeout=s),e.request.trim()&&(n.request=e.request),e.response.trim()&&(n.response=e.response),e.engine==="exec"){const t=e.command.split(`
`).map(r=>r.trim()).filter(Boolean);if(t.length>0){const r={command:t},l=D(e.env);Object.keys(l).length>0&&(r.env=l),n.exec=r}}return n}function D(e){const n={};for(const s of e.split(`
`)){const t=s.trim();if(!t||t.startsWith("#"))continue;const r=t.indexOf("=");r<=0||(n[t.slice(0,r).trim()]=t.slice(r+1).trim())}return n}function z(e){if(!e.enabled)return null;const n=e.timeout.trim();return n&&!/^[0-9]+(\.[0-9]+)?(ns|us|µs|ms|s|m|h)$/.test(n)?`脚本超时格式不正确：${n}，例如 50ms / 1s`:!e.request.trim()&&!e.response.trim()?"脚本钩子已启用，但请求钩子与响应钩子都为空":e.engine==="exec"&&e.command.split(`
`).map(t=>t.trim()).filter(Boolean).length===0?"exec 引擎需要填写启动命令，例如 python3 与 runner 路径":null}export{K as D,B as M,L as P,A as S,F as Y,I as a,J as b,O as c,G as d,j as e,N as f,M as g,H as h,W as i,z as j,U as n,u as s};
