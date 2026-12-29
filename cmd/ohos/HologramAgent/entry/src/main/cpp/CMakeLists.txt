cmake_minimum_required(VERSION 3.5.0)
project(hologram_ha_conn LANGUAGES C CXX)

set(CMAKE_C_STANDARD 99)
set(CMAKE_CXX_STANDARD 17)

set(NATIVERENDER_ROOT_PATH ${CMAKE_CURRENT_SOURCE_DIR})
set(HA_CONN_ROOT ${CMAKE_CURRENT_SOURCE_DIR}/../../../../../../../csrc)

include_directories(
    ${NATIVERENDER_ROOT_PATH}
    ${HA_CONN_ROOT}/include
    ${HA_CONN_ROOT}/src
)

# 与 GUI / waiter 共用仓库根 csrc/ 的同一份 C 连接核源码，不复制副本。
add_library(ha_conn SHARED
    ha_conn_napi.cpp
    ${HA_CONN_ROOT}/src/ha_conn.c
    ${HA_CONN_ROOT}/src/ha_conn_ws.c
    ${HA_CONN_ROOT}/src/ha_conn_sse.c
)

target_link_libraries(ha_conn PUBLIC libace_napi.z.so)
