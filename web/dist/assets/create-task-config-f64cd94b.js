const A={sql:"查库",redis:"查缓存",kafka:"查 Kafka"},j={sql:"SQL 查询",redis:"Redis 命令",kafka:"Kafka 消息"},I=["lua","js","go","exec"],M={lua:"Lua（内置，开销最低）",js:"JavaScript（goja）",go:"Go（yaegi，禁止阻塞原语）",exec:"exec 外部进程（Python 等）"},B={enabled:!1,engine:"lua",timeout:"50ms",request:"",response:"",command:"",env:""},K=["http","grpc","websocket","kafka","redis"],N=["GET","POST","PUT","DELETE","PATCH"],F={protocol:"http",method:"GET",url:"https://api.example.com",path:"",concurrency:2,requests:10,duration:0,timeout:30,rampUp:0,body:"",grpcService:"",grpcMethod:"",grpcReflection:!0,grpcProtoFile:"",grpcTLS:!1,grpcInsecure:!1,grpcCodec:"json",grpcStreamMessages:1,grpcStreamInterval:0,kafkaBrokers:"127.0.0.1:9092",kafkaTopic:"",kafkaKey:"",kafkaCodec:"raw",kafkaProtoFile:"",kafkaMessageType:"",kafkaCompression:"none",kafkaAcks:"all",kafkaHotKeyRatio:0,kafkaHotKeys:"",kafkaAllowedTopics:"",redisAddr:"127.0.0.1:6379",redisUsername:"",redisPassword:"",redisDB:0,redisPoolSize:200,redisCommand:"",redisArgs:"",chaosEnabled:!1,chaosLatency:0,chaosJitter:0,chaosErrorRate:0,chaosDropRate:0,chaosMessage:""},U=`protocol: http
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
`,H={indent:2,lineWidth:120,noRefs:!0};function u(e){return e.split(/[,，\n]/).map(i=>i.trim()).filter(Boolean)}let C=0;function h(e){return C+=1,`${e}-${C}`}function G(e,i){const t={sql:"main_db",redis:"main_cache",kafka:"main_mq"}[e];let r=t,l=2;for(;i.some(m=>m.name===r);)r=`${t}_${l}`,l+=1;return{id:h("conn"),name:r,kind:e,driver:"mysql",dsn:"",addr:"127.0.0.1:6379",password:"",db:"0",brokers:"127.0.0.1:9092"}}function z(e){return{id:h("conn"),name:e.name,kind:e.type,driver:e.driver||"mysql",dsn:e.dsn||"",addr:e.addr||"",password:e.password||"",db:String(e.db??0),brokers:(e.brokers??[]).join(",")}}function W(e,i){const s=i.find(t=>t.kind===e)?.name??"";return{id:h("proc"),kind:e,name:"",connection:s,query:e==="sql"?"SELECT 1 AS one":"",command:e==="redis"?"GET":"",args:"",output:"",outputVariables:"",timeout:3,onError:"continue",enabled:!0,mode:"produce",topic:"",key:"",value:"",readCount:1}}function x(e){const i={};for(const s of e){const t=s.name.trim();if(t){if(s.kind==="sql"){const r={type:"sql",dsn:s.dsn.trim()};s.driver.trim()&&s.driver!=="auto"&&(r.driver=s.driver.trim()),i[t]=r;continue}if(s.kind==="redis"){const r={type:"redis",addr:s.addr.trim()};s.password.trim()&&(r.password=s.password.trim()),s.db.trim()&&(r.db=Number(s.db)),i[t]=r;continue}i[t]={type:"kafka",brokers:u(s.brokers)}}}return i}function q(e){return e.map(i=>{const s={type:i.kind,connection:i.connection.trim(),enabled:i.enabled,on_error:i.onError,timeout:`${i.timeout}s`};if(i.name.trim()&&(s.name=i.name.trim()),i.output.trim()&&(s.output=i.output.trim()),i.kind==="sql"){s.query=i.query.trim();const t=u(i.outputVariables);return t.length>0&&(s.output_variables=t),s}if(i.kind==="redis"){s.command=i.command.trim();const t=i.args.split(`
`).map(r=>r.trim()).filter(Boolean);return t.length>0&&(s.args=t),s}return s.mode=i.mode,s.topic=i.topic.trim(),i.mode==="produce"?(i.key.trim()&&(s.key=i.key.trim()),s.value=i.value):s.read_count=i.readCount,s})}function J(e){const i=new Set;for(const s of e){const t=s.key.trim();if(t){if(!/^[A-Za-z_][A-Za-z0-9_]*$/.test(t))return`变量名「${t}」不合法：只能包含字母、数字、下划线，且不能以数字开头`;if(i.has(t))return`变量名「${t}」重复`;i.add(t)}}return null}function V(e,i){const s=new Set(e.map(t=>t.name.trim()).filter(Boolean));for(const t of i){const r=`${A[t.kind]}处理器${t.name.trim()?`「${t.name.trim()}」`:""}`;if(!t.connection.trim())return`${r}未选择连接`;if(!s.has(t.connection.trim()))return`${r}引用的连接「${t.connection.trim()}」不存在`;if(t.kind==="sql"){if(!t.query.trim())return`${r}缺少 SQL 语句`;if(!t.output.trim()&&u(t.outputVariables).length===0)return`${r}需要填写输出变量或结果变量`}if(t.kind==="redis"&&!t.command.trim())return`${r}缺少 Redis 命令`;if(t.kind==="kafka"){if(!t.topic.trim())return`${r}缺少 Topic`;if(t.mode==="produce"&&!t.value.trim())return`${r}缺少消息体`;if(t.mode==="consume"&&!t.output.trim())return`${r}缺少结果变量`}}for(const t of e){const r=t.name.trim();if(r){if(t.kind==="sql"&&!t.dsn.trim())return`连接「${r}」缺少 DSN`;if(t.kind==="redis"&&!t.addr.trim())return`连接「${r}」缺少地址`;if(t.kind==="kafka"&&u(t.brokers).length===0)return`连接「${r}」缺少 Broker`}}return null}function Q(e,i,s,t,r,l,m,P,R=[]){const y=e.protocol==="grpc",O=e.protocol==="kafka",b=e.protocol==="redis",w=e.protocol==="websocket",a={protocol:e.protocol,concurrency:e.concurrency,timeout:`${e.timeout}s`};e.duration>0?a.duration=`${e.duration}s`:a.requests=e.requests;const d={};for(const n of i)n.key.trim()&&(d[n.key.trim()]=n.value.trim());if(y){a.url=e.url.trim().replace(/^(https?|grpc):\/\//i,"").split(/[/?#]/)[0];const n={use_reflection:e.grpcReflection,service:e.grpcService.trim(),method:e.grpcMethod.trim()};e.grpcProtoFile.trim()&&(n.proto_file=e.grpcProtoFile.trim()),Object.keys(d).length>0&&(n.metadata=d),e.grpcTLS&&(n.tls={enabled:!0,insecure_skip_verify:e.grpcInsecure}),e.grpcCodec==="binary"&&(n.codec="binary");const o={};e.grpcStreamMessages>0&&(o.messages=e.grpcStreamMessages),e.grpcStreamInterval>0&&(o.interval=`${e.grpcStreamInterval}ms`),Object.keys(o).length>0&&(n.stream=o),a.grpc=n}else if(O){const n=e.kafkaTopic.trim();n&&(a.topic=n);const o=e.kafkaKey.trim();o&&(a.key=o),Object.keys(d).length>0&&(a.headers=d);const c={brokers:u(e.kafkaBrokers)};e.kafkaCodec==="protobuf"&&(c.codec="protobuf",e.kafkaProtoFile.trim()&&(c.proto_file=e.kafkaProtoFile.trim()),e.kafkaMessageType.trim()&&(c.message_type=e.kafkaMessageType.trim())),e.kafkaCompression!=="none"&&(c.compression=e.kafkaCompression),e.kafkaAcks!=="all"&&(c.acks=e.kafkaAcks,c.idempotent=!1),e.kafkaHotKeyRatio>0&&(c.hot_key_ratio=e.kafkaHotKeyRatio);const p=u(e.kafkaHotKeys);p.length>0&&(c.hot_keys=p);const $=u(e.kafkaAllowedTopics);$.length>0&&(c.allowed_topics=$),a.kafka=c}else if(b){const n=e.redisCommand.trim();n&&(a.command=n);const o=e.redisArgs.split(`
`).map(p=>p.trim()).filter(Boolean);o.length>0&&(a.args=o);const c={addr:e.redisAddr.trim()};e.redisUsername.trim()&&(c.username=e.redisUsername.trim()),e.redisPassword.trim()&&(c.password=e.redisPassword.trim()),e.redisDB>0&&(c.db=e.redisDB),e.redisPoolSize>0&&(c.pool_size=e.redisPoolSize),a.redis=c}else if(w)a.url=e.url.trim(),Object.keys(d).length>0&&(a.headers=d);else{a.method=e.method,a.url=e.url;const n=e.path.trim();n&&(a.url=String(e.url).replace(/\/+$/,"")+(n.startsWith("/")?n:`/${n}`)),Object.keys(d).length>0&&(a.headers=d)}if(e.rampUp>0&&(a.advanced={ramp_up:`${e.rampUp}s`}),e.chaosEnabled){const n={enabled:!0};e.chaosLatency>0&&(n.latency=`${e.chaosLatency}ms`),e.chaosJitter>0&&(n.jitter=`${e.chaosJitter}ms`),e.chaosErrorRate>0&&(n.error_rate=e.chaosErrorRate/100),e.chaosDropRate>0&&(n.drop_rate=e.chaosDropRate/100),e.chaosMessage.trim()&&(n.error_message=e.chaosMessage.trim()),a.chaos=n}const S=e.body.trim();S&&!b&&(a.body=S);const k=s.filter(n=>!(y&&n.type==="STATUS_CODE")).map(n=>{const o={type:n.type};return n.expect.trim()&&(o.expect=n.type==="STATUS_CODE"?Number(n.expect):n.expect.trim()),n.type==="JSONPATH"&&n.jsonpath.trim()&&(o.jsonpath=n.jsonpath.trim()),o}),f=t.filter(n=>n.name.trim()).map(n=>{const o={name:n.name.trim(),type:n.type},c=n.value.trim();return c&&(n.type==="jsonpath"&&(o.jsonpath=c),n.type==="regex"&&(o.regex=c),n.type==="header"&&(o.header=c)),o});if(k.length>0||f.length>0){const n={name:"main"};k.length>0&&(n.verify=k),f.length>0&&(n.extractors=f),a.apis=[n]}const _=x(r);Object.keys(_).length>0&&(a.connections=_);const g={};for(const n of R){const o=n.key.trim();o&&(g[o]=n.value)}Object.keys(g).length>0&&(a.variables=g);const v=q(l);v.length>0&&(a.pre_processors=v);const E=q(m);E.length>0&&(a.post_processors=E);const T=D(P);return T&&(a.script=T),a}function D(e){if(!e.enabled)return null;const i={engine:e.engine},s=e.timeout.trim();if(s&&(i.timeout=s),e.request.trim()&&(i.request=e.request),e.response.trim()&&(i.response=e.response),e.engine==="exec"){const t=e.command.split(`
`).map(r=>r.trim()).filter(Boolean);if(t.length>0){const r={command:t},l=L(e.env);Object.keys(l).length>0&&(r.env=l),i.exec=r}}return i}function L(e){const i={};for(const s of e.split(`
`)){const t=s.trim();if(!t||t.startsWith("#"))continue;const r=t.indexOf("=");r<=0||(i[t.slice(0,r).trim()]=t.slice(r+1).trim())}return i}function X(e){if(!e.enabled)return null;const i=e.timeout.trim();return i&&!/^[0-9]+(\.[0-9]+)?(ns|us|µs|ms|s|m|h)$/.test(i)?`脚本超时格式不正确：${i}，例如 50ms / 1s`:!e.request.trim()&&!e.response.trim()?"脚本钩子已启用，但请求钩子与响应钩子都为空":e.engine==="exec"&&e.command.split(`
`).map(t=>t.trim()).filter(Boolean).length===0?"exec 引擎需要填写启动命令，例如 python3 与 runner 路径":null}export{F as D,N as M,j as P,I as S,H as Y,B as a,Q as b,J as c,A as d,W as e,M as f,U as g,K as h,z as i,V as j,X as k,G as n,u as s};
