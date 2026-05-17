#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""go-stress exec 脚本插件 runner

协议见 Go 侧 scripting/execscript 包注释，摘要：
    从 stdin 逐行读一个 JSON 请求对象，向 stdout 写回一行 JSON 响应对象
    请求行：{"phase":"request","source":"...","vars":{},"req":{...},"resp":null}
    响应行：{"vars":{},"req":{...},"logs":[],"error":""}

phase 取 request / response / tick：tick 是后台保活阶段，
req 与 resp 均为 null，脚本里可以直接发网络请求（import urllib.request 等）

用法（配置 script.exec.command）：
    ["python3", "runner.py"]

内置函数与 config 里 {{函数}} 的模板函数同名同集合（config.NewVariableResolver
的 funcMap，`var` 除外）：脚本里直接写 randomInt / dateFormat / md5 / join 即可，
和写模板是同一种记法另有三个脚本专用函数：log、hmacSHA256、jsonPath
依赖只有标准库
"""

import base64 as _base64
import builtins as _builtins
import datetime
import hashlib
import hmac
import itertools
import json
import math
import os
import random
import re
import socket
import sys
import time
import urllib.parse

# 随机字符串的字符集，与 go-toolbox random 包（CAPITAL/LOWERCASE/NUMBER）一致
_CAPITAL = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
_LOWERCASE = "abcdefghijklmnopqrstuvwxyz"
_NUMBER = "0123456789"

# 随机候选集：直接抄 config/variable.go 的包级切片，保证两端产出同一批值
_RANDOM_USER_AGENTS = (
    "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/91.0.4472.124 Safari/537.36",
    "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/91.0.4472.124 Safari/537.36",
    "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/91.0.4472.124 Safari/537.36",
    "Mozilla/5.0 (iPhone; CPU iPhone OS 14_6 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/14.0 Mobile/15E148 Safari/604.1",
)
_RANDOM_FIRST_NAMES = ("Zhang", "Wang", "Li", "Liu", "Chen", "Yang", "Huang", "Zhao", "Wu", "Zhou")
_RANDOM_LAST_NAMES = ("Wei", "Fang", "Lei", "Na", "Ming", "Qiang", "Jing", "Hua", "Ping", "Tao")
_RANDOM_CITIES = ("Beijing", "Shanghai", "Guangzhou", "Shenzhen", "Hangzhou", "Chengdu", "Wuhan", "Nanjing", "Xi'an", "Chongqing")
_RANDOM_COUNTRIES = ("China", "USA", "Japan", "UK", "Germany", "France", "Canada", "Australia", "India", "Brazil")
_RANDOM_COLORS = ("red", "blue", "green", "yellow", "purple", "orange", "pink", "black", "white", "gray")

# 月份/星期名用英文常量而不是 strftime("%B"/"%A")：Go 的时间布局永远是英文，
# strftime 会跟着 locale 变，两端就会对不上
_MONTH_FULL = ("January", "February", "March", "April", "May", "June",
               "July", "August", "September", "October", "November", "December")
_MONTH_SHORT = ("Jan", "Feb", "Mar", "Apr", "May", "Jun",
                "Jul", "Aug", "Sep", "Oct", "Nov", "Dec")
_WEEKDAY_FULL = ("Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday")
_WEEKDAY_SHORT = ("Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun")

# Go duration 的分量：1h30m、30m、500ms、1.5h……
_DURATION_UNIT_SECONDS = {
    "ns": 1e-9,
    "us": 1e-6,
    "µs": 1e-6,
    "μs": 1e-6,
    "ms": 1e-3,
    "s": 1.0,
    "m": 60.0,
    "h": 3600.0,
}
_DURATION_PART = re.compile(r"(\d+(?:\.\d+)?)(ns|us|µs|μs|ms|s|m|h)")

# seq() 的模块级自增计数器：同一进程内跨多次脚本调用持续累加
_SEQUENCE = itertools.count(1)


# ---------------------------------------------------------------- 内部小工具

def _to_bytes(value):
    """把脚本里传进来的值统一转成 bytes（字符串按 UTF-8 编码）"""
    if isinstance(value, bytes):
        return value
    if isinstance(value, bytearray):
        return bytes(value)
    if isinstance(value, str):
        return value.encode("utf-8")
    return str(value).encode("utf-8")


def _to_text(value):
    """把任意值转成字符串（None 给空串，与 Go 侧 nil 渲染成空文本一致）"""
    if value is None:
        return ""
    if isinstance(value, bytes):
        return value.decode("utf-8", errors="replace")
    return str(value)


def _to_int(value, default=0):
    """宽松转整数：解析失败给默认值（Go 侧转换失败同样是零值）"""
    if isinstance(value, bool):
        return int(value)
    if isinstance(value, int):
        return value
    if isinstance(value, float):
        if math.isnan(value) or math.isinf(value):
            return default
        return int(value)
    text = _to_text(value).strip()
    if not text:
        return default
    try:
        return int(text, 10)
    except ValueError:
        pass
    try:
        return int(float(text))
    except ValueError:
        return default


def _to_float(value, default=0.0):
    """宽松转浮点：解析失败给默认值"""
    if isinstance(value, bool):
        return float(value)
    if isinstance(value, (int, float)):
        return float(value)
    text = _to_text(value).strip()
    if not text:
        return default
    try:
        return float(text)
    except ValueError:
        return default


def _number(value):
    """整数值的浮点数按整数返回：{{ceil 1.2}} 这类模板渲染成 2 而不是 2.0"""
    if isinstance(value, float) and math.isfinite(value) and value == int(value):
        return int(value)
    return value


def _rand_int(low, high):
    """与 random.RandInt 一致：左闭右开，high == low 时返回 low，high < low 时交换"""
    if high == low:
        return low
    if high < low:
        low, high = high, low
    return random.randrange(low, high)


def _rand_string(length, charset):
    """从字符集里逐位取字符"""
    length = _to_int(length)
    if length <= 0:
        return ""
    return "".join(random.choice(charset) for _ in range(length))


def _pick(items):
    """从元组里随机取一项（与 random.RandInt(0, len-1) 等价）"""
    return items[_rand_int(0, len(items))]


def _shift_years(moment, years):
    """按 Go AddDate 的语义加减年份（2 月 29 日回落到 2 月 28 日）"""
    target = moment.year + years
    try:
        return moment.replace(year=target)
    except ValueError:
        return moment.replace(year=target, day=28)


def _parse_time_text(text):
    """解析时间文本：RFC3339（含纳秒）与常见的日期时间写法"""
    text = text.strip()
    if not text:
        return None
    candidate = text.replace("Z", "+00:00")
    # Python 3.9 的 fromisoformat 只认到微秒，先把多余的纳秒位截掉
    candidate = re.sub(r"(\.\d{6})\d+", r"\1", candidate)
    try:
        return datetime.datetime.fromisoformat(candidate)
    except ValueError:
        pass
    for layout in ("%Y-%m-%d %H:%M:%S", "%Y-%m-%d", "%Y/%m/%d"):
        try:
            return datetime.datetime.strptime(text, layout)
        except ValueError:
            continue
    return None


def _to_datetime(value):
    """把 datetime / date / 时间戳 / 时间文本统一成带本地时区的 datetime"""
    if isinstance(value, datetime.datetime):
        moment = value
    elif isinstance(value, datetime.date):
        moment = datetime.datetime(value.year, value.month, value.day)
    elif isinstance(value, bool):
        return None
    elif isinstance(value, (int, float)):
        moment = datetime.datetime.fromtimestamp(float(value))
    else:
        moment = _parse_time_text(_to_text(value))
        if moment is None:
            return None
    if moment.tzinfo is None:
        # 裸时间按本地时区解释，Z07:00 与 MST 才有东西可输出
        moment = moment.astimezone()
    return moment


def _offset_text(moment, with_colon, zero_as_z):
    """按 Go 布局输出时区偏移：Z07:00 / -07:00 / -0700"""
    offset = moment.utcoffset()
    seconds = 0 if offset is None else int(offset.total_seconds())
    if seconds == 0 and zero_as_z:
        return "Z"
    sign = "-" if seconds < 0 else "+"
    total = -seconds if seconds < 0 else seconds
    hours, minutes = total // 3600, (total % 3600) // 60
    if with_colon:
        return "%s%02d:%02d" % (sign, hours, minutes)
    return "%s%02d%02d" % (sign, hours, minutes)


def _hour12(moment):
    """12 小时制的小时（0 点给 12）"""
    hour = moment.hour % 12
    return 12 if hour == 0 else hour


def _period(moment, upper):
    """AM/PM 标记"""
    marker = "AM" if moment.hour < 12 else "PM"
    return marker if upper else marker.lower()


# Go 时间布局 -> 渲染函数字典按「最长 token 优先」的顺序被匹配，
# 因此 2006 不会先被 2 吃掉、January 不会先被 Jan 吃掉
_GO_LAYOUT_RENDERERS = {
    "2006": lambda m: "%04d" % m.year,
    "06": lambda m: "%02d" % (m.year % 100),
    "January": lambda m: _MONTH_FULL[m.month - 1],
    "Jan": lambda m: _MONTH_SHORT[m.month - 1],
    "01": lambda m: "%02d" % m.month,
    "1": lambda m: "%d" % m.month,
    "Monday": lambda m: _WEEKDAY_FULL[m.weekday()],
    "Mon": lambda m: _WEEKDAY_SHORT[m.weekday()],
    "02": lambda m: "%02d" % m.day,
    "2": lambda m: "%d" % m.day,
    "15": lambda m: "%02d" % m.hour,
    "03": lambda m: "%02d" % _hour12(m),
    "3": lambda m: "%d" % _hour12(m),
    "04": lambda m: "%02d" % m.minute,
    "4": lambda m: "%d" % m.minute,
    "05": lambda m: "%02d" % m.second,
    "5": lambda m: "%d" % m.second,
    ".000": lambda m: ".%03d" % (m.microsecond // 1000),
    "PM": lambda m: _period(m, True),
    "pm": lambda m: _period(m, False),
    "MST": lambda m: m.tzname() or "",
    "Z07:00": lambda m: _offset_text(m, True, True),
    "-07:00": lambda m: _offset_text(m, True, False),
    "Z0700": lambda m: _offset_text(m, False, True),
    "-0700": lambda m: _offset_text(m, False, False),
}
_GO_LAYOUT_TOKENS = tuple(sorted(_GO_LAYOUT_RENDERERS, key=len, reverse=True))


def _format_go_time(value, layout):
    """按 Go 时间布局格式化；value 可以是 datetime，也可以是 RFC3339 字符串"""
    moment = _to_datetime(value)
    if moment is None:
        raise ValueError("时间格式不正确（需要 datetime、时间戳或 RFC3339）: %r" % (value,))
    layout = "" if layout is None else _to_text(layout)
    if not layout:
        return ""
    parts = []
    index = 0
    while index < len(layout):
        for token in _GO_LAYOUT_TOKENS:
            if layout.startswith(token, index):
                parts.append(_GO_LAYOUT_RENDERERS[token](moment))
                index += len(token)
                break
        else:
            parts.append(layout[index])
            index += 1
    return "".join(parts)


def _parse_go_duration(text):
    """解析 Go duration 文本（24h、30m、1h30m、1.5h、500ms、0）"""
    text = _to_text(text).strip()
    if text == "0":
        return datetime.timedelta(0)
    sign = 1
    if text.startswith("-"):
        sign = -1
        text = text[1:]
    elif text.startswith("+"):
        text = text[1:]
    total = 0.0
    position = 0
    for match in _DURATION_PART.finditer(text):
        if match.start() != position:
            raise ValueError("dateAdd 时长 %r 不合法" % (text,))
        total += float(match.group(1)) * _DURATION_UNIT_SECONDS[match.group(2)]
        position = match.end()
    if position != len(text) or position == 0:
        raise ValueError("dateAdd 时长 %r 不合法" % (text,))
    return datetime.timedelta(seconds=sign * total)


# ---------------------------------------------------------------- 环境与序号

def env(key):
    """读环境变量，不存在给空串"""
    return os.environ.get(_to_text(key), "")


def seq():
    """模块级自增序号（从 1 开始，同一 runner 进程内持续累加）"""
    return next(_SEQUENCE)


# ---------------------------------------------------------------- 时间函数

def now():
    """当前时间（Python datetime），可直接喂给 dateFormat"""
    return datetime.datetime.now()


def unix():
    """当前秒级时间戳"""
    return int(time.time())


def unixTime():
    """当前秒级时间戳（unix 的别名）"""
    return int(time.time())


def unixNano():
    """当前纳秒级时间戳"""
    return time.time_ns()


def timestamp():
    """当前毫秒级时间戳"""
    return time.time_ns() // 1000000


def date(format):
    """按 Go 布局格式化当前时间，例如 "2006-01-02 15:04:05"、"20060102"、"15:04:05" """
    return _format_go_time(datetime.datetime.now(), format)


def dateAdd(duration):
    """当前时间加一个 Go duration（"24h"、"30m"、"1h30m"），返回 datetime"""
    return datetime.datetime.now() + _parse_go_duration(duration)


def dateFormat(t, format):
    """按 Go 布局格式化给定时间；t 可以是 now() 的结果或 RFC3339 字符串"""
    return _format_go_time(t, format)


# ---------------------------------------------------------------- 随机函数

def randomInt(min, max):
    """随机整数（与 random.RandInt 一致，左闭右开）"""
    return _rand_int(_to_int(min), _to_int(max))


def randomFloat(min, max):
    """随机浮点数，落在 [min, max)"""
    low, high = _to_float(min), _to_float(max)
    return low + random.random() * (high - low)


def randomString(length):
    """随机大小写字母 + 数字"""
    return _rand_string(length, _CAPITAL + _LOWERCASE + _NUMBER)


def randomAlpha(length):
    """随机大小写字母"""
    return _rand_string(length, _CAPITAL + _LOWERCASE)


def randomNumber(length):
    """随机数字串"""
    return _rand_string(length, _NUMBER)


def randomUUID():
    """随机 UUID 形态字符串（8-4-4-4-12，小写字母 + 数字）"""
    return "-".join(_rand_string(n, _LOWERCASE + _NUMBER) for n in (8, 4, 4, 4, 12))


def uuid():
    """随机 UUID 形态字符串（randomUUID 的别名）"""
    return randomUUID()


def randomBool():
    """随机布尔值"""
    return random.random() < 0.5


def randomEmail():
    """随机邮箱"""
    return "user_%s@example.com" % _rand_string(8, _LOWERCASE + _NUMBER)


def randomPhone():
    """随机手机号形态字符串"""
    return "1%s" % _rand_string(10, _NUMBER)


def randomIP():
    """随机 IPv4 地址"""
    return "%d.%d.%d.%d" % (_rand_int(1, 255), _rand_int(0, 255),
                            _rand_int(0, 255), _rand_int(1, 255))


def randomMAC():
    """随机 MAC 地址（小写十六进制，冒号分隔）"""
    return ":".join("%02x" % _rand_int(0, 256) for _ in range(6))


def randomUserAgent():
    """随机 User-Agent"""
    return _pick(_RANDOM_USER_AGENTS)


def randomName():
    """随机英文姓名（姓 + 名）"""
    return _pick(_RANDOM_FIRST_NAMES) + _pick(_RANDOM_LAST_NAMES)


def randomCity():
    """随机城市"""
    return _pick(_RANDOM_CITIES)


def randomCountry():
    """随机国家"""
    return _pick(_RANDOM_COUNTRIES)


def randomColor():
    """随机颜色名"""
    return _pick(_RANDOM_COLORS)


def randomHexColor():
    """随机十六进制颜色值，例如 #1a2b3c"""
    return "#%02x%02x%02x" % (_rand_int(0, 256), _rand_int(0, 256), _rand_int(0, 256))


def randomDate():
    """最近一年内的随机日期（2006-01-02）"""
    days = _rand_int(0, 365)
    return (datetime.datetime.now() - datetime.timedelta(days=days)).strftime("%Y-%m-%d")


def randomTime():
    """随机时间（15:04:05）"""
    return "%02d:%02d:%02d" % (_rand_int(0, 23), _rand_int(0, 59), _rand_int(0, 59))


def randomDateTime():
    """最近一年内的随机日期时间（2006-01-02 15:04:05）"""
    base = datetime.datetime.now() - datetime.timedelta(days=_rand_int(0, 365))
    return _format_go_time(base.replace(hour=_rand_int(0, 23),
                                        minute=_rand_int(0, 59),
                                        second=_rand_int(0, 59),
                                        microsecond=0), "2006-01-02 15:04:05")


def randomPrice(min, max):
    """随机价格字符串，保留两位小数"""
    price = _rand_int(_to_int(min) * 100, _to_int(max) * 100)
    return "%.2f" % (price / 100.0)


def randomIDCard():
    """简化版 18 位身份证号（地区码 + 生日 + 顺序码 + X）"""
    area = "%06d" % _rand_int(110000, 659000)
    birth = _shift_years(datetime.datetime.now(), -_rand_int(18, 60))
    birth = birth - datetime.timedelta(days=_rand_int(0, 365))
    return area + birth.strftime("%Y%m%d") + "%03d" % _rand_int(0, 999) + "X"


# ---------------------------------------------------------------- 字符串函数

def upper(s):
    """转大写"""
    return _to_text(s).upper()


def lower(s):
    """转小写"""
    return _to_text(s).lower()


def title(s):
    """每个单词首字母大写、其余小写（与 stringx.ToTitle 的分词规则一致）"""
    text = _to_text(s)
    result = []
    at_word_start = True
    for char in text:
        result.append(char.upper() if at_word_start else char.lower())
        at_word_start = char.isspace()
    return "".join(result)


def trim(s):
    """去掉首尾空白"""
    return _to_text(s).strip()


def trimPrefix(s, prefix):
    """去掉前缀"""
    text, head = _to_text(s), _to_text(prefix)
    if head and text.startswith(head):
        return text[len(head):]
    return text


def trimSuffix(s, suffix):
    """去掉后缀"""
    text, tail = _to_text(s), _to_text(suffix)
    if tail and text.endswith(tail):
        return text[:-len(tail)]
    return text


def substr(s, start, length):
    """按字符（rune）截取，越界安全"""
    text = _to_text(s)
    start, length = _to_int(start), _to_int(length)
    if start < 0 or start >= len(text):
        return ""
    end = start + length
    if end > len(text) or end < start:
        end = len(text)
    return text[start:end]


def replace(s, old, new):
    """全量替换"""
    return _to_text(s).replace(_to_text(old), _to_text(new))


def split(s, sep):
    """按分隔符切分成列表（sep 为空串时按字符切）"""
    text, sep = _to_text(s), _to_text(sep)
    if not sep:
        return list(text)
    return text.split(sep)


def join(arr, sep):
    """把列表拼成字符串"""
    if isinstance(arr, str):
        return arr
    if isinstance(arr, (list, tuple)):
        items = arr
    else:
        items = [arr]
    return _to_text(sep).join(_to_text(item) for item in items)


def contains(s, substr):
    """是否包含子串"""
    return _to_text(substr) in _to_text(s)


def hasPrefix(s, prefix):
    """是否以某前缀开头"""
    return _to_text(s).startswith(_to_text(prefix))


def hasSuffix(s, suffix):
    """是否以某后缀结尾"""
    return _to_text(s).endswith(_to_text(suffix))


def repeat(s, count):
    """重复字符串若干次（次数非正给空串）"""
    count = _to_int(count)
    if count <= 0:
        return ""
    return _to_text(s) * count


def reverse(s):
    """按字符（rune）反转"""
    return _to_text(s)[::-1]


# ---------------------------------------------------------------- 哈希与编解码

def md5(data):
    """十六进制小写 MD5"""
    return hashlib.md5(_to_bytes(data)).hexdigest()


def sha1(data):
    """十六进制小写 SHA-1"""
    return hashlib.sha1(_to_bytes(data)).hexdigest()


def sha256(data):
    """十六进制小写 SHA-256"""
    return hashlib.sha256(_to_bytes(data)).hexdigest()


def base64(data):
    """标准 Base64 编码"""
    return _base64.b64encode(_to_bytes(data)).decode("ascii")


def base64Decode(data):
    """标准 Base64 解码，解不开给空串（Go 侧同样忽略错误）"""
    try:
        raw = _base64.b64decode(_to_bytes(data), validate=False)
    except (ValueError, TypeError):
        return ""
    return raw.decode("utf-8", errors="replace")


def urlEncode(data):
    """查询串转义（与 Go 的 url.QueryEscape 一致：空格转 +、斜杠转义）"""
    return urllib.parse.quote_plus(_to_bytes(data).decode("utf-8", errors="replace"), safe="")


def urlDecode(data):
    """查询串反转义，解不开给空串"""
    try:
        return urllib.parse.unquote_plus(_to_text(data))
    except (ValueError, TypeError):
        return ""


def hexEncode(data):
    """十六进制编码"""
    return _to_bytes(data).hex()


def hexDecode(data):
    """十六进制解码，解不开给空串（Go 侧同样忽略错误）"""
    try:
        return bytes.fromhex(_to_text(data)).decode("utf-8", errors="replace")
    except ValueError:
        return ""


def _der_read_tlv(data, offset):
    """读一个 DER TLV，返回 (tag, value, 下一个偏移)"""
    tag = data[offset]
    offset += 1
    length = data[offset]
    offset += 1
    if length & 0x80:
        size = length & 0x7F
        length = int.from_bytes(data[offset:offset + size], "big")
        offset += size
    return tag, data[offset:offset + length], offset + length


def _pem_to_der(pem_text):
    """去掉 PEM 头尾与换行，得到 DER 字节"""
    lines = []
    for line in _to_text(pem_text).splitlines():
        line = line.strip()
        if not line or line.startswith("-----"):
            continue
        lines.append(line)
    return _base64.b64decode("".join(lines))


def _rsa_public_numbers(pem_der):
    """从 DER 里取出 RSA 公钥的 (n, e)，兼容 PKIX 与 PKCS#1 两种结构"""
    _, outer, _ = _der_read_tlv(pem_der, 0)
    tag, first, offset = _der_read_tlv(outer, 0)
    if tag == 0x30:
        # PKIX：SEQUENCE { AlgorithmIdentifier, BIT STRING { SEQUENCE { n, e } } }
        _, bit_string, _ = _der_read_tlv(outer, offset)
        inner = bit_string[1:]
        _, key_seq, _ = _der_read_tlv(inner, 0)
        _, n_bytes, key_offset = _der_read_tlv(key_seq, 0)
        _, e_bytes, _ = _der_read_tlv(key_seq, key_offset)
        return int.from_bytes(n_bytes, "big"), int.from_bytes(e_bytes, "big")
    # PKCS#1：SEQUENCE { INTEGER n, INTEGER e }
    _, e_bytes, _ = _der_read_tlv(outer, offset)
    return int.from_bytes(first, "big"), int.from_bytes(e_bytes, "big")


def _mgf1(seed, length):
    """OAEP 的 MGF1（SHA-256）"""
    out = b""
    counter = 0
    while len(out) < length:
        out += hashlib.sha256(seed + counter.to_bytes(4, "big")).digest()
        counter += 1
    return out[:length]


def rsaOAEPEncrypt(publicKeyPEM, plaintext):
    """RSA-OAEP(SHA-256) 加密后输出 Base64，与服务端 rsa.DecryptOAEP(sha256) 对齐"""
    modulus, exponent = _rsa_public_numbers(_pem_to_der(publicKeyPEM))
    size = (modulus.bit_length() + 7) // 8
    message = _to_text(plaintext).encode("utf-8")
    hash_len = 32
    if len(message) > size - 2 * hash_len - 2:
        raise ValueError("明文超出 RSA-OAEP 可加密长度")
    seed = os.urandom(hash_len)
    db = hashlib.sha256(b"").digest() + b"\x00" * (size - len(message) - 2 * hash_len - 2) + b"\x01" + message
    db_mask = _mgf1(seed, size - hash_len - 1)
    masked_db = bytes(a ^ b for a, b in zip(db, db_mask))
    seed_mask = _mgf1(masked_db, hash_len)
    masked_seed = bytes(a ^ b for a, b in zip(seed, seed_mask))
    encoded = b"\x00" + masked_seed + masked_db
    # 模块级 pow 是模板函数（两参数），取模幂运算必须显式走内建 pow
    ciphertext = _builtins.pow(int.from_bytes(encoded, "big"), exponent, modulus)
    return _base64.b64encode(ciphertext.to_bytes(size, "big")).decode("ascii")


# ---------------------------------------------------------------- 数学函数

def add(a, b):
    """整数加"""
    return _to_int(a) + _to_int(b)


def sub(a, b):
    """整数减"""
    return _to_int(a) - _to_int(b)


def mul(a, b):
    """整数乘"""
    return _to_int(a) * _to_int(b)


def div(a, b):
    """整数除（向 0 截断，与 Go 一致）；除数为 0 给 0"""
    left, right = _to_int(a), _to_int(b)
    if right == 0:
        return 0
    quotient = (-left if left < 0 else left) // (-right if right < 0 else right)
    return -quotient if (left < 0) != (right < 0) else quotient


def mod(a, b):
    """整数取模（结果符号跟被除数，与 Go 一致）；除数为 0 给 0"""
    left, right = _to_int(a), _to_int(b)
    if right == 0:
        return 0
    return left - right * div(left, right)


def max(a, b):
    """较大值"""
    left, right = _to_int(a), _to_int(b)
    return left if left > right else right


def min(a, b):
    """较小值"""
    left, right = _to_int(a), _to_int(b)
    return left if left < right else right


def abs(n):
    """绝对值"""
    value = _to_int(n)
    return -value if value < 0 else value


def pow(x, y):
    """幂运算"""
    try:
        return _number(math.pow(_to_float(x), _to_float(y)))
    except (ValueError, OverflowError):
        return float("nan")


def sqrt(x):
    """平方根（负数给 NaN，与 math.Sqrt 一致）"""
    value = _to_float(x)
    if value < 0:
        return float("nan")
    return _number(math.sqrt(value))


def ceil(x):
    """向上取整"""
    return int(math.ceil(_to_float(x)))


def floor(x):
    """向下取整"""
    return int(math.floor(_to_float(x)))


def round(x):
    """四舍五入且远离 0（与 math.Round 一致，不用 Python 的银行家舍入）"""
    value = _to_float(x)
    if math.isnan(value) or math.isinf(value):
        return value
    if value >= 0:
        return int(math.floor(value + 0.5))
    return int(math.ceil(value - 0.5))


# ---------------------------------------------------------------- 主机与条件

def localIP():
    """本机内网 IP，取不到给 127.0.0.1"""
    try:
        for address in socket.gethostbyname_ex(socket.gethostname())[2]:
            if not address.startswith("127."):
                return address
    except OSError:
        pass
    return "127.0.0.1"


def hostname():
    """主机名，取不到给空串"""
    try:
        return socket.gethostname()
    except OSError:
        return ""


def ternary(condition, trueVal, falseVal):
    """条件表达式"""
    return trueVal if condition else falseVal


def default(value, defaultValue):
    """value 为 None 或空串时返回默认值"""
    if value is None or value == "":
        return defaultValue
    return value


def toString(v):
    """转字符串（Python 的 str）"""
    return str(v)


def toInt(s):
    """转整数，解析失败给 0"""
    return _to_int(s)


def toFloat(s):
    """转浮点数，解析失败给 0"""
    return _to_float(s)


# ---------------------------------------------------------------- 脚本专用函数

def hmacSHA256(key, data):
    """十六进制小写 HMAC-SHA256（模板里没有 HMAC，脚本签名单独补）"""
    return hmac.new(_to_bytes(key), _to_bytes(data), hashlib.sha256).hexdigest()


def hmacSHA256Base64(key, data):
    """HMAC-SHA256 后取标准 Base64，与模板的 hmacSHA256Base64 一致"""
    digest = hmac.new(_to_bytes(key), _to_bytes(data), hashlib.sha256).digest()
    return _base64.b64encode(digest).decode("ascii")


def jsonPath(body, path):
    """按简单点号路径取 JSON 字段，支持 $.a.b 与 $.a.0.b（列表用下标）

    body 可以是 JSON 文本或已经解析好的对象；取不到返回 None，
    脚本里写 `jsonPath(body, "$.x") or "default"` 即可兜底
    """
    if isinstance(body, (bytes, bytearray)):
        body = body.decode("utf-8", errors="replace")
    if isinstance(body, str):
        try:
            current = json.loads(body)
        except ValueError:
            return None
    else:
        current = body

    path = _to_text(path).strip()
    if path.startswith("$"):
        path = path[1:]
    if path.startswith("."):
        path = path[1:]
    if not path:
        return current

    for segment in path.split("."):
        if not segment:
            continue
        if isinstance(current, dict):
            if segment not in current:
                return None
            current = current[segment]
            continue
        if isinstance(current, list):
            try:
                index = int(segment)
            except ValueError:
                return None
            if index < 0 or index >= len(current):
                return None
            current = current[index]
            continue
        return None
    return current


# 注入脚本命名空间的函数名：与 config 的模板函数同名，外加 log/hmacSHA256/jsonPath
_SCRIPT_FUNCTION_NAMES = (
    "env", "seq", "now", "unix", "unixTime", "unixNano", "timestamp",
    "date", "dateAdd", "dateFormat",
    "randomInt", "randomFloat", "randomString", "randomAlpha", "randomNumber",
    "randomUUID", "uuid", "randomBool",
    "randomEmail", "randomPhone", "randomIP", "randomMAC", "randomUserAgent",
    "randomName", "randomCity", "randomCountry", "randomColor", "randomHexColor",
    "randomDate", "randomTime", "randomDateTime", "randomPrice", "randomIDCard",
    "upper", "lower", "title", "trim", "trimPrefix", "trimSuffix", "substr",
    "replace", "split", "join", "contains", "hasPrefix", "hasSuffix",
    "repeat", "reverse",
    "md5", "sha1", "sha256", "base64", "base64Decode", "urlEncode", "urlDecode",
    "hexEncode", "hexDecode", "rsaOAEPEncrypt", "hmacSHA256Base64",
    "add", "sub", "mul", "div", "mod", "max", "min", "abs", "pow", "sqrt",
    "ceil", "floor", "round",
    "localIP", "hostname", "ternary", "default", "toString", "toInt", "toFloat",
    "hmacSHA256", "jsonPath",
)


def _normalize_request(req):
    """把 req 规范成脚本友好的 dict：headers 一定是 dict，脚本可以直接写 header"""
    if not isinstance(req, dict):
        return req
    if not isinstance(req.get("headers"), dict):
        req["headers"] = {}
    return req


def run_script(source, vars_, req, resp, logs, phase="request"):
    """在独立命名空间里执行脚本，返回执行结束后的命名空间"""

    def log(*args):
        """脚本日志：收集起来由 go-stress 统一打印"""
        logs.append(" ".join(str(arg) for arg in args))

    env = {
        # 允许脚本 import 标准库（例如自己算签名）；动态 import 需要 __import__
        "__builtins__": __builtins__,
        "__name__": "__go_stress_script__",
        "vars": vars_,
        "req": req,
        "resp": resp,
        "phase": phase,
        "log": log,
    }
    for name in _SCRIPT_FUNCTION_NAMES:
        env[name] = globals()[name]
    exec(compile(source, "<go-stress-script>", "exec"), env, env)
    return env


def handle(message):
    """处理一条请求行，返回响应行"""
    logs = []
    source = message.get("source") or ""
    phase = message.get("phase") or "request"
    vars_ = message.get("vars")
    if not isinstance(vars_, dict):
        vars_ = {}
    req = _normalize_request(message.get("req"))
    resp = message.get("resp")
    if isinstance(resp, dict):
        resp = dict(resp)  # 响应只读：复制一份，脚本改了也不影响协议语义

    try:
        env = run_script(source, vars_, req, resp, logs, phase)
    except BaseException as exc:  # 脚本异常只回错误行，runner 本身继续服务下一条
        return {"vars": vars_, "req": req, "logs": logs,
                "error": "%s: %s" % (type(exc).__name__, exc)}

    # 脚本可以整体替换 vars / req（重新赋值），所以以命名空间里的最终值为准
    final_vars = env.get("vars")
    if isinstance(final_vars, dict):
        vars_ = final_vars
    final_req = env.get("req")
    if isinstance(final_req, dict):
        req = final_req
    return {"vars": vars_, "req": req, "logs": logs, "error": ""}


def write_line(payload):
    """写回一行 JSON 并立刻刷新：go-stress 按行等响应，缓冲会让它一直等"""
    sys.stdout.write(json.dumps(payload, ensure_ascii=False, default=str) + "\n")
    sys.stdout.flush()


def main():
    # 统一 UTF-8：Windows 默认代码页下中文变量会编解码失败
    for stream in (sys.stdin, sys.stdout):
        if hasattr(stream, "reconfigure"):
            stream.reconfigure(encoding="utf-8", errors="replace")

    for line in sys.stdin:
        line = line.strip()
        if not line:
            continue
        try:
            message = json.loads(line)
        except ValueError as exc:
            write_line({"error": "请求行不是合法 JSON: %s" % exc})
            continue
        if not isinstance(message, dict):
            write_line({"error": "请求行必须是 JSON 对象"})
            continue
        write_line(handle(message))

    # stdin 关闭说明 go-stress 不再需要本进程，正常退出
    return 0


if __name__ == "__main__":
    sys.exit(main())
